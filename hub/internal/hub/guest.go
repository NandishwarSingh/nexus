package hub

import (
	"context"
	"io"
	"io/fs"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/store"
	"github.com/NandishwarSingh/nexus/hub/internal/vault"
)

// Visitors get their own copy of the hub on their own address. It reads the same public
// database, its vault can't be opened because there is none behind it, it has no library
// and no Claude, and it knows only the requests listed here. A request that isn't on the
// list doesn't exist for them, so nothing new is ever open by accident.

var forGuests = map[string]bool{
	"GET /api/boot": true, "GET /api/feed": true, "GET /api/items": true, "GET /api/items/{id}": true,
	"GET /api/map": true, "GET /api/map/{id}": true, "GET /api/path": true, "GET /api/search": true, "GET /api/reel": true, "GET /api/bundles/{id}": true, "GET /api/after/{id}": true, "GET /api/mixes": true, "GET /img/{file}": true,
}

// Visitors makes the copy of the hub they see.
func (h *Hub) Visitors() *Hub {
	return &Hub{DB: h.DB.Visitor(), Vault: &vault.Vault{}, Graph: h.Graph, Log: h.Log, Pics: h.Pics, Guest: true}
}

// lockSeen is the state of the lock as the app shows it. A visitor isn't told anything about it.
func (h *Hub) lockSeen() Lock {
	if h.Guest {
		return Lock{}
	}
	return h.Lock()
}

// shelf keeps answers that are the same for every visitor for a minute.
type shelf struct {
	mu sync.Mutex
	by map[string]shelved
}

type shelved struct {
	v  any
	at time.Time
}

func kept[T any](h *Hub, key string, f func() (T, error)) (T, error) {
	if !h.Guest {
		return f()
	}
	h.keep.mu.Lock()
	defer h.keep.mu.Unlock()
	if x, ok := h.keep.by[key]; ok && time.Since(x.at) < time.Minute {
		return x.v.(T), nil
	}
	v, err := f()
	if err != nil {
		return v, err
	}
	if h.keep.by == nil {
		h.keep.by = map[string]shelved{}
	}
	h.keep.by[key] = shelved{v, time.Now()}
	return v, nil
}

// stations are the radio stations. Ones without a safe address go through the hub, and it doesn't do that for visitors.
func (h *Hub) stations(ctx context.Context) ([]View, error) {
	l, err := h.list(ctx, `WHERE kind = 'radio' ORDER BY title`)
	if h.Guest {
		l = slices.DeleteFunc(l, func(v View) bool { return !strings.HasPrefix(v.Src, "https://") })
	}
	return l, err
}

func guestWhy(i store.Item, t store.Topic) string {
	name := t.Name
	switch {
	case t.Slot == "news":
		return "Today's news from " + i.Site + "."
	case i.Kept:
		return "Picked by hand for " + name + "."
	case t.Slot == "new":
		return name + " is being tried out here for a while."
	}
	return "From " + i.Site + ", for " + name + "."
}

// GuestHandler serves visitors. host is the only name it answers to, open says whether the owner lets anyone in right now.
func (h *Hub) GuestHandler(host string, app fs.FS, open func() bool) http.Handler {
	mux := http.NewServeMux()
	all := h.onto(mux)
	on := func(pattern string, f func(http.ResponseWriter, *http.Request) error) {
		if forGuests[pattern] {
			all(pattern, f)
		}
	}
	h.feedRoutes(on)
	h.mapRoutes(on)
	h.pictureRoutes(on)
	h.reelRoutes(on)
	h.bundleRoutes(on)
	h.songRoutes(on)
	h.mixRoutes(on)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok\n") })
	mux.HandleFunc("GET /robots.txt", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "User-agent: *\nDisallow: /\n")
	})
	mux.HandleFunc("GET /", h.app(app))
	l := &limiter{rate: 25, most: 250}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := w.Header()
		s.Set("X-Content-Type-Options", "nosniff")
		s.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		s.Set("Content-Security-Policy", policy)
		s.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		s.Set("X-Robots-Tag", "noindex, nofollow")
		name, _, _ := strings.Cut(r.Host, ":")
		if r.URL.Path != "/healthz" {
			switch {
			case host != "" && !strings.EqualFold(name, host):
				http.NotFound(w, r)
				return
			case !open():
				http.Error(w, "This page is closed right now.", http.StatusNotFound)
				return
			case !l.take(caller(r), time.Now()):
				s.Set("Retry-After", "5")
				http.Error(w, "Too many requests. Wait a few seconds.", http.StatusTooManyRequests)
				return
			}
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		mux.ServeHTTP(w, r)
	})
}

// caller is the address tailscale saw. It adds it at the end, whatever a visitor wrote there before.
func caller(r *http.Request) string {
	l := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
	return strings.TrimSpace(l[len(l)-1])
}

// limiter gives every address so many requests a second, with a store of them for opening a page.
type limiter struct {
	rate, most float64
	mu         sync.Mutex
	by         map[string]*allowance
}

type allowance struct {
	left float64
	at   time.Time
}

func (l *limiter) take(who string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.by == nil || len(l.by) > 5000 {
		l.by = map[string]*allowance{}
	}
	a := l.by[who]
	if a == nil {
		a = &allowance{l.most, now}
		l.by[who] = a
	}
	a.left = min(l.most, a.left+now.Sub(a.at).Seconds()*l.rate)
	a.at = now
	if a.left < 1 {
		return false
	}
	a.left--
	return true
}

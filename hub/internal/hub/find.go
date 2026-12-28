package hub

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/fetch"
	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// Searching goes out to other places too, and one tap brings a result in. What was found waits here for that
// tap: the app only names it, so nothing gets in that the hub didn't find itself.

const (
	foundStays = time.Hour
	foundMost  = 900
	youAdded   = "You added this yourself."
)

type hit struct {
	fetch.Found
	at time.Time
}

type hits struct {
	mu sync.Mutex
	by map[string]hit
}

func (l *hits) keep(found []fetch.Found) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.by == nil || len(l.by) > foundMost {
		old := l.by
		l.by = map[string]hit{}
		for id, x := range old {
			if time.Since(x.at) < foundStays/4 {
				l.by[id] = x
			}
		}
	}
	for _, f := range found {
		l.by[f.ID] = hit{f, time.Now()}
	}
}

func (l *hits) get(id string) (fetch.Found, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	x, ok := l.by[id]
	return x.Found, ok && time.Since(x.at) < foundStays
}

// FoundView is one result from somewhere else.
type FoundView struct {
	View
	// Here says that it's in the feed already.
	Here bool `json:"here,omitempty"`
	// Show says that it's a whole show, which can be followed.
	Show bool `json:"show,omitempty"`
}

// Find asks one other place.
func (h *Hub) Find(ctx context.Context, place, q string) ([]FoundView, error) {
	l, err := h.look(ctx, place, q)
	if err != nil {
		return nil, err
	}
	out := make([]FoundView, 0, len(l))
	for _, f := range l {
		if v, err := h.Views(ctx, []string{f.ID}); err == nil && len(v) == 1 {
			out = append(out, FoundView{View: v[0], Here: true})
			continue
		}
		v := FoundView{View: h.view(f.Item, names{}, false), Show: f.Feed != "" && f.Src == ""}
		if f.Img != "" {
			v.Img, v.W, v.H = "/api/find/"+f.ID+"/picture", f.W, f.H
		}
		out = append(out, v)
	}
	return out, nil
}

// look asks a place and remembers what it said.
func (h *Hub) look(ctx context.Context, place, q string) ([]fetch.Found, error) {
	l, err := h.Fetch.Find(ctx, place, q)
	if err != nil {
		return nil, err
	}
	for k := range l {
		l[k].URL = store.Canonical(l[k].URL)
		l[k].ID = store.ID(l[k].URL)
	}
	h.hits.keep(l)
	return l, nil
}

// fits guesses the topic something belongs to, from the map and from what's here already.
func (h *Hub) fits(ctx context.Context, title, text string) (topic string) {
	for _, n := range h.Graph.Named(title + " " + text[:min(len(text), 2000)]) {
		if n.Topic != "" && n.Topic != "-" {
			return n.Topic
		}
	}
	if l, err := h.words(ctx, title, "", 1); err == nil && len(l) == 1 {
		return l[0].Topic
	}
	_ = h.DB.QueryRowContext(ctx, `SELECT id FROM topics WHERE weight > 0 AND private = 0 ORDER BY slot <> 'like', place LIMIT 1`).Scan(&topic)
	return topic
}

// bring puts something that was found into the feed. It's the owner's own doing, or done for them, so
// visitors never see it. With keep it doesn't grow old.
func (h *Hub) bring(ctx context.Context, i store.Item, why string, keep bool) error {
	i.Why, i.Kept = why, keep
	if _, err := h.DB.Put(ctx, i); err != nil {
		return err
	}
	// What a source brought and the door let in is there for visitors already. Everything else becomes the owner's.
	_, err := h.DB.ExecContext(ctx, `UPDATE items SET kept = max(kept, ?), mine = CASE WHEN fit = 1 AND source IS NOT NULL THEN mine ELSE 1 END, fit = 1, refused = '', opinion = 'yes' WHERE id = ?`, keep, i.ID)
	return err
}

// passPicture hands on a picture from elsewhere, so that the place it's kept never sees who looks.
func passPicture(w http.ResponseWriter, r *http.Request, from string, keep time.Duration) error {
	b, _, err := safehttp.Get(r.Context(), from, 4<<20, nil)
	if err != nil {
		return errNoPicture
	}
	kind := http.DetectContentType(b)
	if !slices.Contains([]string{"image/jpeg", "image/png", "image/webp", "image/gif"}, kind) {
		return errNoPicture
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Cache-Control", fmt.Sprintf("private, max-age=%d", int(keep.Seconds())))
	_, err = w.Write(b)
	return err
}

func (h *Hub) findRoutes(on route2) {
	on("GET /api/find", func(w http.ResponseWriter, r *http.Request) error {
		q, place := strings.TrimSpace(r.URL.Query().Get("q")), r.URL.Query().Get("place")
		if place == "" {
			return reply(w, map[string]any{"places": fetch.Places})
		}
		if q == "" || len([]rune(q)) > 200 {
			return bad("search for something")
		}
		if !slices.ContainsFunc(fetch.Places, func(p fetch.Place) bool { return p.ID == place }) {
			return bad("there's no such place to search")
		}
		l, err := h.Find(r.Context(), place, q)
		if err != nil {
			h.Log.Info("find", "place", place, "err", err)
			return failure{http.StatusBadGateway, "It didn't answer."}
		}
		return reply(w, map[string]any{"items": l})
	})
	on("GET /api/find/{id}/picture", func(w http.ResponseWriter, r *http.Request) error {
		f, ok := h.hits.get(r.PathValue("id"))
		if !ok || f.Img == "" {
			return errNoPicture
		}
		return passPicture(w, r, f.Img, time.Hour)
	})
	on("POST /api/find/{id}", func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ Topic string }
		if err := read(w, r, &b); err != nil {
			return err
		}
		f, ok := h.hits.get(r.PathValue("id"))
		if !ok {
			return bad("That search is too long ago. Search again.")
		}
		ctx := r.Context()
		if b.Topic == "" {
			b.Topic = h.fits(ctx, f.Title, f.Lede)
		} else if t, err := h.topic(ctx, b.Topic); err != nil {
			return err
		} else {
			b.Topic = t.ID
		}
		if f.Feed != "" && f.Src == "" {
			said, _, _, err := h.AddSource(ctx, "you", store.Source{Kind: "podcast", URL: f.Feed, Title: f.Title, Topic: b.Topic})
			if err != nil {
				return err
			}
			return reply(w, map[string]any{"said": said})
		}
		f.Topic = b.Topic
		if err := h.bring(ctx, f.Item, youAdded, true); err != nil {
			return err
		}
		i, err := h.DB.Item(ctx, f.ID)
		if err != nil {
			return err
		}
		ts, err := h.topics(ctx)
		if err != nil {
			return err
		}
		if i.Kind == "song" && i.YT != "" {
			go func() {
				ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
				defer cancel()
				if _, err := h.around(ctx, i.YT); err == nil {
					h.forgetSongs()
				}
			}()
		}
		return reply(w, map[string]any{"item": h.view(i, ts, true)})
	})
	on("DELETE /api/find/{id}", func(w http.ResponseWriter, r *http.Request) error {
		res, err := h.DB.ExecContext(r.Context(), `DELETE FROM items WHERE id = ? AND mine = 1 AND source IS NULL AND why = ?`, r.PathValue("id"), youAdded)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return bad("That one didn't come from a search.")
		}
		return reply(w, map[string]bool{"ok": true})
	})
}

var errNoPicture = failure{http.StatusNotFound, "no picture"}

var errNoTime = errors.New("that's all for today")

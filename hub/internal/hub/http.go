package hub

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/board"
	"github.com/NandishwarSingh/nexus/hub/internal/graph"
	"github.com/NandishwarSingh/nexus/hub/internal/library"
	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
	"github.com/NandishwarSingh/nexus/hub/internal/vault"
)

// Door decides who gets in. The hub listens only on this machine: tailscale stands in
// front of it and says who is asking, and nobody else can reach it.
type Door struct {
	// Owner is the one tailnet login that may come in.
	Owner string
	// Host is the one name the hub answers to, so another name pointed at this machine gets nothing.
	Host string
	// Deny lists tailnet addresses that may not, such as a public server on the same tailnet.
	Deny []string
	// Token lets the hub's own helpers in, for the tools and nothing else.
	Token string
	// Open turns the check off, for working on the hub on one's own machine.
	Open bool
}

func (d Door) owner(r *http.Request) bool {
	if d.Open {
		return true
	}
	if d.Host != "" && !strings.EqualFold(r.Host, d.Host) {
		return false
	}
	from, _, _ := strings.Cut(r.Header.Get("X-Forwarded-For"), ",")
	return d.Owner != "" && strings.EqualFold(r.Header.Get("Tailscale-User-Login"), d.Owner) && !slices.Contains(d.Deny, strings.TrimSpace(from))
}

func (d Door) helper(r *http.Request) bool {
	t, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return ok && d.Token != "" && subtle.ConstantTimeCompare([]byte(t), []byte(d.Token)) == 1
}

type failure struct {
	code int
	text string
}

func (f failure) Error() string { return f.text }

func bad(text string) error { return failure{http.StatusBadRequest, text} }

func reply(w http.ResponseWriter, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if a, ok := w.(answer); ok && a.packed && len(b) > 1400 {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Vary", "Accept-Encoding")
		b = pack(b, gzip.BestSpeed)
	}
	_, _ = w.Write(b)
	return nil
}

// answer is where a reply goes, and whether whoever asked can take it packed.
type answer struct {
	http.ResponseWriter
	packed bool
}

func (a answer) Unwrap() http.ResponseWriter { return a.ResponseWriter }

// ReadFrom keeps files going straight from the disk to the network.
func (a answer) ReadFrom(r io.Reader) (int64, error) { return io.Copy(a.ResponseWriter, r) }

func unpacks(r *http.Request) bool { return strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") }

func pack(b []byte, level int) []byte {
	var out bytes.Buffer
	z, _ := gzip.NewWriterLevel(&out, level)
	_, _ = z.Write(b)
	_ = z.Close()
	return out.Bytes()
}

func read(w http.ResponseWriter, r *http.Request, v any) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20))
	if err := d.Decode(v); err != nil {
		return bad("that request can't be read")
	}
	return nil
}

func num(r *http.Request, k string, or int) int {
	if n, err := strconv.Atoi(r.URL.Query().Get(k)); err == nil {
		return n
	}
	return or
}

const policy = "default-src 'self'; img-src 'self' data: blob: https://i.ytimg.com; media-src 'self' blob: https:; frame-src https://www.youtube-nocookie.com https://www.youtube.com https://archive.org; script-src 'self' https://www.youtube.com https://www.youtube-nocookie.com; style-src 'self' 'unsafe-inline'; font-src 'self'; connect-src 'self'; worker-src 'self'; manifest-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

// onto adds routes that answer with an error in one shape, whatever went wrong.
func (h *Hub) onto(mux *http.ServeMux) route2 {
	return func(pattern string, f func(http.ResponseWriter, *http.Request) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			err := f(answer{w, unpacks(r)}, r)
			if err == nil {
				return
			}
			var x failure
			code := http.StatusInternalServerError
			switch {
			case errors.As(err, &x):
				code = x.code
			case errors.Is(err, vault.ErrLocked):
				code = http.StatusLocked
			case errors.Is(err, vault.ErrWrong):
				code = http.StatusForbidden
			case errors.Is(err, vault.ErrShort), errors.Is(err, vault.ErrSet), errors.Is(err, library.ErrChecksum):
				code = http.StatusBadRequest
			case errors.Is(err, board.ErrAway), errors.Is(err, board.ErrSilent), errors.Is(err, board.ErrOther), errors.Is(err, board.ErrTest):
				code = http.StatusConflict
			case errors.Is(err, library.ErrOffset):
				code = http.StatusConflict
			case errors.Is(err, library.ErrFull):
				code = http.StatusInsufficientStorage
			case errors.Is(err, library.ErrUnknown), errors.Is(err, os.ErrNotExist), errors.Is(err, sql.ErrNoRows):
				code = http.StatusNotFound
			case r.Context().Err() != nil:
				return
			}
			text := err.Error()
			if code == http.StatusInternalServerError {
				h.Log.Error("request failed", "path", r.URL.Path, "err", err)
				text = "something went wrong in the hub"
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": text})
		})
	}
}

// Handler is everything the hub serves. app holds the built web app, tools is the MCP endpoint.
func (h *Hub) Handler(door Door, app fs.FS, tools http.Handler) http.Handler {
	mux := http.NewServeMux()
	on := h.onto(mux)
	h.feedRoutes(on)
	h.mapRoutes(on)
	h.doorRoutes(on)
	h.vaultRoutes(on)
	h.boardRoutes(on)
	h.libraryRoutes(on)
	h.pictureRoutes(on)
	h.fileRoutes(on)
	h.copyRoutes(on)
	h.changeRoutes(on)
	h.bundleRoutes(on)
	h.reelRoutes(on)
	h.songRoutes(on)
	h.findRoutes(on)
	h.bookmarkRoutes(on)
	h.playlistRoutes(on)
	h.mixRoutes(on)
	h.brainRoutes(on)
	h.studyRoutes(on)
	h.afreshRoutes(on)
	if tools != nil {
		mux.Handle("/mcp", tools)
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok\n") })
	mux.HandleFunc("/", h.app(app))

	// Refuses changes that another website asks the browser to make.
	same := http.NewCrossOriginProtection()
	inner := same.Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := w.Header()
		s.Set("X-Content-Type-Options", "nosniff")
		s.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		s.Set("Content-Security-Policy", policy)
		s.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if r.URL.Path == "/healthz" || door.owner(r) || (r.URL.Path == "/mcp" && door.helper(r)) {
			inner.ServeHTTP(w, r)
			return
		}
		http.Error(w, "This is someone's private home hub.", http.StatusForbidden)
	})
}

// notPages are addresses that are never a page of the app, so a wrong one is an error and not the app.
var notPages = regexp.MustCompile(`^(?:api|assets|img|copy|media|art|file|radio|mcp|study)(?:/|$)`)

// app serves the built web app. Every page is the same document, files with a hash in their name never change.
func (h *Hub) app(files fs.FS) http.HandlerFunc {
	// The files never change while the hub runs, so each is packed once, as small as it gets.
	var packed sync.Map
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "not here", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		st, err := fs.Stat(files, name)
		if name == "" || err != nil || st.IsDir() {
			if notPages.MatchString(name) {
				http.NotFound(w, r)
				return
			}
			name = "index.html"
		}
		if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		if h.Guest && name == "index.html" {
			// The app reads this and leaves out everything a visitor can't do.
			b, err := fs.ReadFile(files, name)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(bytes.Replace(b, []byte("<html "), []byte("<html data-guest "), 1))
			return
		}
		if kind := texts[filepath.Ext(name)]; kind != "" && unpacks(r) {
			b, ok := packed.Load(name)
			if !ok {
				whole, err := fs.ReadFile(files, name)
				if err != nil {
					http.NotFound(w, r)
					return
				}
				b, _ = packed.LoadOrStore(name, pack(whole, gzip.BestCompression))
			}
			w.Header().Set("Content-Type", kind)
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Vary", "Accept-Encoding")
			w.Header().Set("Content-Length", strconv.Itoa(len(b.([]byte))))
			if r.Method == http.MethodGet {
				_, _ = w.Write(b.([]byte))
			}
			return
		}
		http.ServeFileFS(w, r, files, name)
	}
}

// texts are the files of the app that get much smaller when they're packed.
var texts = map[string]string{".html": "text/html; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".svg": "image/svg+xml", ".webmanifest": "application/manifest+json"}

type route2 = func(pattern string, f func(http.ResponseWriter, *http.Request) error)

/* --------------------------------------------------------------- feed, items -- */

type topicView struct {
	store.Topic
	Trial   string   `json:"trial,omitempty"`
	Sources []string `json:"sources"`
	Count   int      `json:"count"`
}

func (h *Hub) topicViews(ctx context.Context) ([]topicView, error) {
	ts, err := h.DB.Topics(ctx)
	if err != nil {
		return nil, err
	}
	src := map[string][]string{}
	rows, err := h.DB.QueryContext(ctx, `SELECT topic, title FROM sources WHERE off = 0 AND title <> '' ORDER BY last_ok = 0, title`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var t, n string
		if err := rows.Scan(&t, &n); err != nil {
			rows.Close()
			return nil, err
		}
		n, _, _ = strings.Cut(n, " | ")
		src[t] = append(src[t], n)
	}
	rows.Close()
	out := []topicView{}
	for _, t := range ts {
		v := topicView{Topic: t, Sources: src[t.ID]}
		if v.Sources == nil {
			v.Sources = []string{}
		}
		_ = h.DB.QueryRowContext(ctx, `SELECT count(*) FROM items WHERE fit = 1 AND topic = ? AND `+ready, t.ID).Scan(&v.Count)
		if v.Count == 0 {
			continue
		}
		if t.Slot == "new" {
			v.Trial = "New here."
			if t.Because != "" {
				v.Trial = "New, " + strings.TrimSuffix(t.Because, ".") + "."
			}
		}
		if h.Guest {
			// What led here is about the owner.
			v.Because = ""
			if v.Trial != "" {
				v.Trial = "Being tried out."
			}
		}
		var id string
		_ = h.DB.QueryRowContext(ctx, `SELECT id FROM items WHERE fit = 1 AND topic = ? AND img_state = 'ok' AND w >= 300 ORDER BY kept DESC, date DESC LIMIT 1`, t.ID).Scan(&id)
		v.Img = "/icons/blank.svg"
		if id != "" {
			v.Img = "/img/" + id + ".jpg"
		}
		out = append(out, v)
	}
	return out, nil
}

func (h *Hub) feedRoutes(on route2) {
	on("GET /api/boot", func(w http.ResponseWriter, r *http.Request) error {
		ctx := r.Context()
		ts, err := kept(h, "topics", func() ([]topicView, error) { return h.topicViews(ctx) })
		if err != nil {
			return err
		}
		m, _ := h.Marks(ctx)
		if h.Guest {
			m = Marks{Votes: map[string]string{}, Kept: map[string]string{}, Saved: []string{}, Seen: []string{}, Muted: []string{}, Followed: []string{}}
		}
		if len(m.Seen) > 300 {
			m.Seen = m.Seen[:300]
		}
		news, err := kept(h, "news", func() ([]View, error) { return h.Headlines(ctx, 6) })
		if err != nil {
			return err
		}
		songs, err := kept(h, "songs", func() ([]View, error) { return h.Songs(ctx, 40) })
		if err != nil {
			return err
		}
		stations, err := h.stations(ctx)
		if err != nil {
			return err
		}
		// An app that opened with a feed it had kept goes on with that one, if it's still known here.
		feed, items, err := h.Page(ctx, r.URL.Query().Get("feed"), 0, 20)
		if err != nil {
			return err
		}
		nodes, links := h.Graph.Size()
		return reply(w, map[string]any{"topics": ts, "marks": m, "headlines": news, "mix": songs, "stations": stations, "feed": map[string]any{"name": feed, "items": items}, "vault": h.lockSeen(),
			"claude": h.Asker != nil && h.Asker.Ready(ctx), "guest": h.Guest, "study": h.studies(), "map": map[string]int{"nodes": nodes, "links": links}, "at": time.Now().UTC().Format(time.RFC3339)})
	})
	on("GET /api/feed", func(w http.ResponseWriter, r *http.Request) error {
		name, items, err := h.Page(r.Context(), r.URL.Query().Get("name"), num(r, "at", 0), min(max(num(r, "n", 20), 1), 50))
		if err != nil {
			return err
		}
		return reply(w, map[string]any{"name": name, "items": items})
	})
	on("GET /api/items", func(w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		where, args := []string{ready}, []any{}
		add := func(s string, a ...any) { where, args = append(where, s), append(args, a...) }
		switch g := q.Get("group"); g {
		case "":
		case "news":
			add(`topic IN (SELECT id FROM topics WHERE slot = 'news')`)
		case "read":
			add(`kind = 'article' AND topic NOT IN (SELECT id FROM topics WHERE slot = 'news')`)
		case "posts":
			add(`kind = 'post'`)
		case "songs":
			add(`kind = 'song'`)
		case "videos":
			add(`kind IN ('video', 'film')`)
		case "listen":
			where = []string{`(kind = 'podcast' OR kind = 'radio')`}
		case "look":
			add(`kind IN ('picture', 'comic', 'program')`)
		case "new":
			add(`topic IN (SELECT id FROM topics WHERE slot = 'new')`)
		default:
			return bad("no such group")
		}
		if t := q.Get("topic"); t != "" {
			add(`topic = ?`, t)
		}
		order := `date DESC`
		if q.Get("sort") == "top" {
			order = `likes DESC, views DESC, date DESC`
		} else if q.Get("sort") == "best" {
			// Newer is better, and so is what more people liked. A week is worth ten times the likes.
			order = `kept * 0.5 + (date - unixepoch()) / 604800.0 + log10(1 + likes + views / 60) DESC`
		}
		args = append(args, min(max(num(r, "n", 24), 1), 60), max(num(r, "at", 0), 0))
		l, err := h.list(r.Context(), `WHERE `+strings.Join(where, " AND ")+` ORDER BY `+order+` LIMIT ? OFFSET ?`, args...)
		if err != nil {
			return err
		}
		if q.Get("group") != "" {
			l = spread(l)
		}
		return reply(w, map[string]any{"items": l})
	})
	on("GET /api/items/{id}", func(w http.ResponseWriter, r *http.Request) error {
		ctx, id := r.Context(), r.PathValue("id")
		if strings.HasPrefix(id, "lib-") {
			v, ok := h.ownViews(ctx)[id]
			if !ok {
				return os.ErrNotExist
			}
			notes, _ := h.notes(id)
			return reply(w, map[string]any{"item": v, "comments": []any{}, "notes": notes, "near": []any{}, "place": h.place(id)})
		}
		i, err := h.DB.Item(ctx, id)
		if err != nil {
			return err
		}
		ts, err := h.topics(ctx)
		if err != nil {
			return err
		}
		v := h.view(i, ts, true)
		if len(v.Path) == 0 {
			v.Path = h.way(ctx, i, ts[i.Topic])
		}
		c, err := h.DB.Comments(ctx, id)
		if err != nil {
			return err
		}
		near, err := h.list(ctx, `WHERE topic = ? AND id <> ? AND `+ready+` ORDER BY kind = ? DESC, date DESC LIMIT 4`, i.Topic, id, i.Kind)
		if err != nil {
			return err
		}
		notes, _ := h.notes(id)
		return reply(w, map[string]any{"item": v, "comments": c, "notes": notes, "near": near, "nodes": h.labels(v.Path), "place": h.place(id)})
	})
	on("POST /api/views", func(w http.ResponseWriter, r *http.Request) error {
		var ids []string
		if err := read(w, r, &ids); err != nil {
			return err
		}
		l, err := h.Views(r.Context(), ids[:min(len(ids), 200)])
		if err != nil {
			return err
		}
		return reply(w, map[string]any{"items": l})
	})
	on("GET /api/lists/{what}", func(w http.ResponseWriter, r *http.Request) error {
		what := map[string]string{"history": "seen", "saved": "save", "liked": "up"}[r.PathValue("what")]
		if what == "" {
			return os.ErrNotExist
		}
		var ids []string
		err := h.Vault.With(func(db *sql.DB) error {
			rows, err := db.Query(`SELECT item FROM marks WHERE what = ? ORDER BY at DESC LIMIT ? OFFSET ?`, what, min(max(num(r, "n", 40), 1), 100), max(num(r, "at", 0), 0))
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id string
				if err := rows.Scan(&id); err != nil {
					return err
				}
				ids = append(ids, id)
			}
			return rows.Err()
		})
		if err != nil {
			return err
		}
		l, err := h.Views(r.Context(), ids)
		if err != nil {
			return err
		}
		return reply(w, map[string]any{"items": l})
	})
	on("PUT /api/marks/{item}/{what}", func(w http.ResponseWriter, r *http.Request) error { return h.mark(w, r, true) })
	on("DELETE /api/marks/{item}/{what}", func(w http.ResponseWriter, r *http.Request) error { return h.mark(w, r, false) })
	on("POST /api/shown", func(w http.ResponseWriter, r *http.Request) error {
		var l []struct{ ID, Slot string }
		if err := read(w, r, &l); err != nil {
			return err
		}
		return h.done(w, func(db *sql.DB) error {
			for _, x := range l[:min(len(l), 200)] {
				if _, err := db.Exec(`INSERT INTO shown (item, at, slot) VALUES (?, unixepoch(), ?) ON CONFLICT (item) DO UPDATE SET at = excluded.at, times = shown.times + 1`, x.ID, x.Slot); err != nil {
					return err
				}
			}
			return nil
		})
	})
	on("PUT /api/places/{item}", func(w http.ResponseWriter, r *http.Request) error {
		var b struct {
			Sec  float64
			Done bool
		}
		if err := read(w, r, &b); err != nil {
			return err
		}
		return h.done(w, func(db *sql.DB) error {
			if b.Done {
				if _, err := db.Exec(`INSERT INTO marks (item, what, at) VALUES (?, 'done', unixepoch()) ON CONFLICT DO NOTHING`, r.PathValue("item")); err != nil {
					return err
				}
				b.Sec = 0
			}
			_, err := db.Exec(`INSERT INTO places (item, sec, at) VALUES (?, ?, unixepoch()) ON CONFLICT (item) DO UPDATE SET sec = excluded.sec, at = excluded.at`, r.PathValue("item"), b.Sec)
			return err
		})
	})
	on("PATCH /api/topics/{id}", func(w http.ResponseWriter, r *http.Request) error {
		var b struct {
			Muted, Followed *bool
			Kept            *string
		}
		if err := read(w, r, &b); err != nil {
			return err
		}
		id := r.PathValue("id")
		if b.Kept != nil && *b.Kept != "" && *b.Kept != "keep" && *b.Kept != "later" {
			return bad("keep, later or nothing")
		}
		return h.done(w, func(db *sql.DB) error {
			if _, err := db.Exec(`INSERT INTO topic_prefs (topic) VALUES (?) ON CONFLICT DO NOTHING`, id); err != nil {
				return err
			}
			if b.Muted != nil {
				if _, err := db.Exec(`UPDATE topic_prefs SET muted = ? WHERE topic = ?`, *b.Muted, id); err != nil {
					return err
				}
			}
			if b.Followed != nil {
				if _, err := db.Exec(`UPDATE topic_prefs SET followed = ? WHERE topic = ?`, *b.Followed, id); err != nil {
					return err
				}
			}
			if b.Kept != nil {
				days := map[string]int{"keep": 7, "later": 30}[*b.Kept]
				if _, err := db.Exec(`UPDATE topic_prefs SET kept = ?, until = CASE ? WHEN 0 THEN 0 ELSE unixepoch() + ? * 86400 END WHERE topic = ?`, *b.Kept, days, days, id); err != nil {
					return err
				}
			}
			return nil
		})
	})
	on("POST /api/items/{id}/notes", func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ Text string }
		if err := read(w, r, &b); err != nil {
			return err
		}
		if b.Text = strings.TrimSpace(b.Text); b.Text == "" || len(b.Text) > 20000 {
			return bad("write something first")
		}
		if err := h.addNote(r.PathValue("id"), "you", b.Text); err != nil {
			return err
		}
		n, err := h.notes(r.PathValue("id"))
		if err != nil {
			return err
		}
		return reply(w, map[string]any{"notes": n})
	})
	gone := func(v int) func(http.ResponseWriter, *http.Request) error {
		return func(w http.ResponseWriter, r *http.Request) error {
			return h.done(w, func(db *sql.DB) error {
				_, err := db.Exec(`UPDATE notes SET gone = ? WHERE id = ?`, v, r.PathValue("id"))
				return err
			})
		}
	}
	on("DELETE /api/notes/{id}", gone(1))
	on("POST /api/notes/{id}/restore", gone(0))
	on("POST /api/ask", func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ Text, Item string }
		if err := read(w, r, &b); err != nil {
			return err
		}
		if b.Text = strings.TrimSpace(b.Text); b.Text == "" || len(b.Text) > 4000 {
			return bad("ask something first")
		}
		a, err := h.Reply(r.Context(), b.Text, b.Item)
		if err != nil {
			return err
		}
		var kept []string
		for _, i := range a.Items {
			kept = append(kept, i.ID)
		}
		_ = h.Vault.With(func(db *sql.DB) error {
			if b.Item != "" {
				if _, err := db.Exec(`INSERT INTO notes (item, who, text, at) VALUES (?, 'you', ?, unixepoch()), (?, 'nexus', ?, unixepoch())`, b.Item, b.Text, b.Item, a.Text); err != nil {
					return err
				}
				return nil
			}
			_, err := db.Exec(`INSERT INTO talk (who, text, items, path, at) VALUES ('you', ?, '', '', unixepoch()), ('nexus', ?, ?, ?, unixepoch())`, b.Text, a.Text, strings.Join(kept, ","), strings.Join(a.Path, ","))
			return err
		})
		out := map[string]any{"answer": a, "nodes": h.labels(a.Path)}
		if b.Item != "" {
			out["notes"], _ = h.notes(b.Item)
		}
		return reply(w, out)
	})
	on("GET /api/talk", func(w http.ResponseWriter, r *http.Request) error {
		type said struct {
			Who   string   `json:"who"`
			Text  string   `json:"text"`
			Items []View   `json:"items,omitempty"`
			Path  []string `json:"path,omitempty"`
		}
		log := []said{}
		var all []string
		err := h.Vault.With(func(db *sql.DB) error {
			rows, err := db.Query(`SELECT who, text, items, path FROM (SELECT * FROM talk ORDER BY id DESC LIMIT 40) ORDER BY id`)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var s said
				var items, path string
				if err := rows.Scan(&s.Who, &s.Text, &items, &path); err != nil {
					return err
				}
				if items != "" {
					s.Items, _ = h.Views(r.Context(), strings.Split(items, ","))
				}
				if path != "" {
					s.Path = strings.Split(path, ",")
					all = append(all, s.Path...)
				}
				log = append(log, s)
			}
			return rows.Err()
		})
		if err != nil && !errors.Is(err, vault.ErrLocked) {
			return err
		}
		goals, err := h.Goals(r.Context())
		if err != nil && !errors.Is(err, vault.ErrLocked) {
			return err
		}
		return reply(w, map[string]any{"log": log, "goals": goals, "nodes": h.labels(all), "claude": h.Asker != nil && h.Asker.Ready(r.Context())})
	})
	on("POST /api/goals", func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ About string }
		if err := read(w, r, &b); err != nil {
			return err
		}
		if b.About = strings.TrimSpace(b.About); b.About == "" || len(b.About) > 120 {
			return bad("say what to look for")
		}
		return h.done(w, func(db *sql.DB) error {
			_, err := db.Exec(`INSERT INTO goals (kind, about, what, want, by, at) VALUES ('look', ?, ?, 1, 'you', unixepoch()) ON CONFLICT DO NOTHING`, b.About, "Look for "+b.About)
			return err
		})
	})
	stop := func(v int) func(http.ResponseWriter, *http.Request) error {
		return func(w http.ResponseWriter, r *http.Request) error {
			return h.done(w, func(db *sql.DB) error {
				_, err := db.Exec(`UPDATE goals SET stopped = ? WHERE id = ?`, v, r.PathValue("id"))
				return err
			})
		}
	}
	on("DELETE /api/goals/{id}", stop(1))
	on("POST /api/goals/{id}/restore", stop(0))
	on("POST /api/links", func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ URL, Topic string }
		if err := read(w, r, &b); err != nil {
			return err
		}
		v, err := h.AddLink(r.Context(), b.URL, b.Topic)
		if err != nil {
			return err
		}
		return reply(w, map[string]any{"item": v})
	})
}

// spread keeps the order but lets no more than two from one place stand together.
func spread(l []View) []View {
	out := make([]View, 0, len(l))
	rest := slices.Clone(l)
	for len(rest) > 0 {
		at := 0
		if n := len(out); n > 0 {
			for k, v := range rest[:min(len(rest), 12)] {
				if v.Site+v.By != out[n-1].Site+out[n-1].By {
					at = k
					break
				}
			}
		}
		out = append(out, rest[at])
		rest = slices.Delete(rest, at, at+1)
	}
	return out
}

func (h *Hub) done(w http.ResponseWriter, f func(*sql.DB) error) error {
	if err := h.Vault.With(f); err != nil {
		return err
	}
	return reply(w, map[string]bool{"ok": true})
}

func (h *Hub) mark(w http.ResponseWriter, r *http.Request, set bool) error {
	item, what := r.PathValue("item"), r.PathValue("what")
	if !slices.Contains([]string{"up", "down", "save", "seen"}, what) {
		return os.ErrNotExist
	}
	var topic, slot, kind string
	_ = h.DB.QueryRowContext(r.Context(), `SELECT i.topic, t.slot, i.kind FROM items i JOIN topics t ON t.id = i.topic WHERE i.id = ?`, item).Scan(&topic, &slot, &kind)
	if set && what == "save" {
		// A saved thing is kept when old ones are cleared out.
		_, _ = h.DB.ExecContext(r.Context(), `UPDATE items SET kept = 1 WHERE id = ?`, item)
	}
	if set && what == "up" && kind == "song" && h.Vault.State().Open {
		go func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*time.Minute)
			defer cancel()
			time.Sleep(2 * time.Second) // the like itself is written first
			if n, err := h.moreSongs(ctx, item, 3); err != nil {
				h.Log.Info("songs: looking for more", "err", err)
			} else if n > 0 {
				h.DB.Note(ctx, "song", "Found "+count(n, "song", "songs")+" that people play together with the ones you like")
			}
		}()
	}
	return h.done(w, func(db *sql.DB) error {
		if !set {
			_, err := db.Exec(`DELETE FROM marks WHERE item = ? AND what = ?`, item, what)
			return err
		}
		if what == "up" || what == "down" {
			if _, err := db.Exec(`DELETE FROM marks WHERE item = ? AND what IN ('up', 'down')`, item); err != nil {
				return err
			}
		}
		_, err := db.Exec(`INSERT INTO marks (item, what, at, topic, slot) VALUES (?, ?, unixepoch(), ?, ?) ON CONFLICT (item, what) DO UPDATE SET at = excluded.at`, item, what, topic, slot)
		if err == nil && (what == "up" || what == "seen") {
			_, err = db.Exec(`UPDATE shown SET times = 0 WHERE item = ?`, item)
		}
		h.Wake()
		return err
	})
}

type Note struct {
	ID   int64  `json:"id"`
	Who  string `json:"who"`
	Text string `json:"text"`
	At   string `json:"at"`
}

func (h *Hub) notes(item string) ([]Note, error) {
	out := []Note{}
	err := h.Vault.With(func(db *sql.DB) error {
		rows, err := db.Query(`SELECT id, who, text, at FROM notes WHERE item = ? AND gone = 0 ORDER BY id`, item)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var n Note
			var at int64
			if err := rows.Scan(&n.ID, &n.Who, &n.Text, &at); err != nil {
				return err
			}
			n.At = time.Unix(at, 0).UTC().Format(time.RFC3339)
			out = append(out, n)
		}
		return rows.Err()
	})
	return out, err
}

func (h *Hub) addNote(item, who, text string) error {
	return h.Vault.With(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO notes (item, who, text, at) VALUES (?, ?, ?, unixepoch())`, item, who, text)
		return err
	})
}

func (h *Hub) place(item string) (sec float64) {
	_ = h.Vault.With(func(db *sql.DB) error {
		return db.QueryRow(`SELECT sec FROM places WHERE item = ?`, item).Scan(&sec)
	})
	return
}

// way finds how an item hangs on the map: from its topic to the first thing it names.
func (h *Hub) way(ctx context.Context, i store.Item, t store.Topic) []string {
	rows, err := h.DB.QueryContext(ctx, `SELECT node FROM mentions WHERE item = ? LIMIT 5`, i.ID)
	if err != nil {
		return []string{}
	}
	defer rows.Close()
	best := []string{}
	for rows.Next() {
		var n string
		if rows.Scan(&n) != nil {
			continue
		}
		if n == t.Node {
			continue
		}
		if p, _ := h.Graph.Path(t.Node, n); p != nil && len(p) <= 5 && (len(best) == 0 || len(p) < len(best)) {
			best = ids(p)
		} else if len(best) == 0 {
			best = []string{n}
		}
	}
	if len(best) == 0 && t.Node != "" {
		return []string{t.Node}
	}
	return best
}

func (h *Hub) labels(ids []string) map[string]string {
	m := map[string]string{}
	for _, id := range ids {
		if n, ok := h.Graph.Get(id); ok {
			m[id] = n.Label
		}
	}
	return m
}

// AddLink fetches a page the owner pasted and finds where it fits.
func (h *Hub) AddLink(ctx context.Context, raw, topic string) (View, error) {
	u := store.Canonical(raw)
	if !strings.HasPrefix(u, "https://") {
		return View{}, bad("that isn't a link")
	}
	i := store.Item{URL: u, Kind: "article", Kept: true, Date: time.Now().Unix(), Why: youAdded}
	title, by, text, img, err := h.Fetch.Page(ctx, raw)
	if err != nil {
		return View{}, failure{http.StatusBadGateway, "That page couldn't be read: " + err.Error() + "."}
	}
	i.Title, i.By, i.Body, i.Img = title, by, text, img
	host := strings.TrimPrefix(u, "https://")
	host, _, _ = strings.Cut(host, "/")
	i.Site = host
	if i.By == "" {
		i.By = host
	}
	if v, ok := strings.CutPrefix(u, "https://youtube.com/watch?v="); ok && len(v) >= 11 {
		i.Kind, i.YT, i.Site, i.Img, i.W, i.H = "video", v[:11], "YouTube", "https://i.ytimg.com/vi/"+v[:11]+"/hq720.jpg", 1280, 720
		i.Title = strings.TrimSuffix(i.Title, " - YouTube")
		i.Body = ""
	}
	if i.Title == "" {
		return View{}, failure{http.StatusBadGateway, "That page has no title, so there's nothing to show."}
	}
	if topic == "" {
		topic = h.fits(ctx, i.Title, text)
	}
	i.Topic = topic
	if _, err := h.DB.Put(ctx, i); err != nil {
		return View{}, err
	}
	i, err = h.DB.Item(ctx, store.ID(u))
	if err != nil {
		return View{}, err
	}
	if _, err := h.DB.ExecContext(ctx, `UPDATE items SET read_state = CASE kind WHEN 'article' THEN 'read' ELSE read_state END, kept = 1, mine = 1, fit = 1, refused = '' WHERE id = ?`, i.ID); err != nil {
		return View{}, err
	}
	ts, err := h.topics(ctx)
	return h.view(i, ts, true), err
}

/* ------------------------------------------------------------ map and search -- */

func (h *Hub) mapRoutes(on route2) {
	on("GET /api/map", func(w http.ResponseWriter, r *http.Request) error {
		n, l := h.Graph.All(min(max(num(r, "n", 70), 10), 300), func(n graph.Node) bool { return n.Topic != "-" })
		return reply(w, map[string]any{"nodes": h.dressed(r.Context(), n), "links": l})
	})
	on("GET /api/map/{id}", func(w http.ResponseWriter, r *http.Request) error {
		n, l, more, ok := h.Graph.Around(r.PathValue("id"), min(max(num(r, "n", 24), 4), 60))
		if !ok {
			return os.ErrNotExist
		}
		return reply(w, map[string]any{"nodes": h.dressed(r.Context(), n), "links": l, "more": more, "items": h.about(r.Context(), r.PathValue("id"), 6, "")})
	})
	on("GET /api/path", func(w http.ResponseWriter, r *http.Request) error {
		n, l := h.Graph.Path(r.URL.Query().Get("from"), r.URL.Query().Get("to"))
		return reply(w, map[string]any{"nodes": h.dressed(r.Context(), n), "links": l})
	})
	on("GET /api/search", func(w http.ResponseWriter, r *http.Request) error {
		ctx, q := r.Context(), strings.TrimSpace(r.URL.Query().Get("q"))
		if q == "" || len(q) > 300 {
			return bad("search for something")
		}
		items, err := h.words(ctx, q, "", 20)
		if err != nil {
			return err
		}
		out := map[string]any{"items": items}
		named := h.Graph.Named(q)
		if len(named) >= 2 {
			n, l := h.Graph.Path(named[0].ID, named[1].ID)
			p := map[string]any{"from": named[0].Label, "to": named[1].Label}
			if n != nil {
				p["nodes"], p["links"], p["say"], p["items"] = h.dressed(ctx, n), l, route(n, l), h.about(ctx, n[len(n)-1].ID, 2, "")
			}
			out["path"] = p
		}
		if n := h.Graph.Lookup(q, 6); len(n) > 0 {
			out["nodes"] = h.dressed(ctx, n)
			start := map[string]float64{n[0].ID: 1}
			var near []View
			seen := map[string]bool{}
			for _, i := range items {
				seen[i.ID] = true
			}
			for _, x := range h.Graph.Spread(start, 10) {
				for _, v := range h.about(ctx, x.ID, 2, "") {
					if !seen[v.ID] && len(near) < 5 {
						seen[v.ID] = true
						near = append(near, v)
					}
				}
			}
			out["near"] = near
		}
		var own []View
		for _, v := range h.ownViews(ctx) {
			if all(strings.ToLower(v.Title+" "+v.By), strings.Fields(strings.ToLower(q))) {
				own = append(own, v)
			}
		}
		slices.SortFunc(own, func(a, b View) int { return strings.Compare(a.Title, b.Title) })
		out["own"] = own[:min(len(own), 12)]
		if h.Guest {
			return reply(w, out)
		}
		if hits, err := h.Lib.Find(q, "", false, 8); err == nil {
			out["files"] = hits
		} else if errors.Is(err, vault.ErrLocked) {
			out["locked"] = true
		} else {
			return err
		}
		return reply(w, out)
	})
}

func all(text string, words []string) bool {
	return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) })
}

type nodeView struct {
	graph.Node
	Slot string `json:"slot,omitempty"`
	Item string `json:"item,omitempty"`
}

func (h *Hub) dressed(ctx context.Context, l []graph.Node) []nodeView {
	ts, _ := h.topics(ctx)
	out := []nodeView{}
	for _, n := range l {
		v := nodeView{Node: n}
		if t, ok := ts[n.Topic]; ok && t.Slot != "news" {
			v.Slot = t.Slot
		}
		var id, state string
		err := h.DB.QueryRowContext(ctx, `SELECT i.id, i.img_state FROM items i JOIN mentions m ON m.item = i.id WHERE m.node = ? AND i.fit = 1 AND i.img_state = 'ok' ORDER BY i.kept DESC, i.topic = ? DESC, i.date DESC LIMIT 1`, n.ID, n.Topic).Scan(&id, &state)
		if err == nil && h.Guest {
			_, err = h.DB.Item(ctx, id)
		}
		if err == nil {
			v.Item = id
			if n.Topic != "" {
				v.Img = "/img/" + id + ".jpg"
			}
		}
		out = append(out, v)
	}
	return out
}

/* --------------------------------------------------------------------- vault -- */

// tries slows down guessing: five wrong passwords, then a wait that doubles.
type tries struct {
	mu    sync.Mutex
	wrong int
	until time.Time
}

func (t *tries) try(f func() error) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if d := time.Until(t.until); d > 0 {
		return failure{http.StatusTooManyRequests, fmt.Sprintf("Too many tries. Wait %d seconds.", int(d.Seconds())+1)}
	}
	err := f()
	if errors.Is(err, vault.ErrWrong) {
		if t.wrong++; t.wrong >= 5 {
			t.until = time.Now().Add(min(30*time.Second<<min(t.wrong-5, 7), time.Hour))
		}
	} else if err == nil {
		t.wrong = 0
	}
	return err
}

func (h *Hub) vaultRoutes(on route2) {
	guard := &tries{}
	pass := func(f func(ctx context.Context, b struct{ Password, Next string }) error) func(http.ResponseWriter, *http.Request) error {
		return func(w http.ResponseWriter, r *http.Request) error {
			var b struct{ Password, Next string }
			if err := read(w, r, &b); err != nil {
				return err
			}
			if len(b.Password) > 1000 || len(b.Next) > 1000 {
				return bad("that's too long")
			}
			// Finishes even when the phone's screen goes off halfway through.
			if err := guard.try(func() error { return f(context.WithoutCancel(r.Context()), b) }); err != nil {
				return err
			}
			return reply(w, h.Lock())
		}
	}
	on("GET /api/vault", func(w http.ResponseWriter, r *http.Request) error { return reply(w, h.Lock()) })
	on("POST /api/vault/password", pass(func(ctx context.Context, b struct{ Password, Next string }) error {
		if h.Vault.State().Password {
			return h.Vault.ChangePassword(ctx, b.Password, b.Next)
		}
		return h.Vault.SetPassword(ctx, b.Next)
	}))
	on("POST /api/vault/unlock", pass(func(ctx context.Context, b struct{ Password, Next string }) error {
		return h.Vault.Unlock(ctx, b.Password)
	}))
	on("POST /api/vault/lock", func(w http.ResponseWriter, r *http.Request) error {
		if s := h.Vault.State(); !s.Password && !s.Board {
			return bad("Choose a master password first, or nothing could open it again.")
		}
		if err := h.lockUp(); err != nil {
			return err
		}
		return reply(w, h.Lock())
	})
	on("GET /api/reads", func(w http.ResponseWriter, r *http.Request) error {
		type look struct {
			At     string `json:"at"`
			Client string `json:"client"`
			Tool   string `json:"tool"`
			About  string `json:"about"`
			Doc    string `json:"doc"`
		}
		out := []look{}
		err := h.Vault.With(func(db *sql.DB) error {
			rows, err := db.Query(`SELECT at, client, tool, about, doc FROM reads ORDER BY at DESC LIMIT 100`)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var l look
				var at int64
				if err := rows.Scan(&at, &l.Client, &l.Tool, &l.About, &l.Doc); err != nil {
					return err
				}
				l.At = time.Unix(at, 0).UTC().Format(time.RFC3339)
				out = append(out, l)
			}
			return rows.Err()
		})
		if err != nil && !errors.Is(err, vault.ErrLocked) {
			return err
		}
		return reply(w, map[string]any{"locked": err != nil, "reads": out, "open": h.Pref("mcp") != "off", "own": h.Pref("mcp-own") != "off", "change": h.Pref("mcp-change") != "off", "signin": h.SignIn})
	})
	on("PUT /api/prefs/{key}", func(w http.ResponseWriter, r *http.Request) error {
		k := r.PathValue("key")
		if !slices.Contains([]string{"mcp", "mcp-own", "mcp-change"}, k) {
			return os.ErrNotExist
		}
		var b struct{ Value string }
		if err := read(w, r, &b); err != nil {
			return err
		}
		return h.done(w, func(db *sql.DB) error {
			_, err := db.Exec(`INSERT INTO prefs (k, v) VALUES (?, ?) ON CONFLICT (k) DO UPDATE SET v = excluded.v`, k, b.Value)
			return err
		})
	})
	on("GET /api/status", func(w http.ResponseWriter, r *http.Request) error { return reply(w, h.Status(r.Context())) })
}

func (h *Hub) Pref(k string) (v string) {
	_ = h.Vault.With(func(db *sql.DB) error { return db.QueryRow(`SELECT v FROM prefs WHERE k = ?`, k).Scan(&v) })
	return
}

/* ------------------------------------------------------------------- library -- */

func (h *Hub) libraryRoutes(on route2) {
	on("GET /api/library", func(w http.ResponseWriter, r *http.Request) error {
		gone := r.URL.Query().Get("removed") == "1"
		works, err := h.Lib.Works(r.Context(), gone)
		if err != nil {
			return err
		}
		docs, err := h.Lib.Docs(gone)
		if err != nil && !errors.Is(err, vault.ErrLocked) {
			return err
		}
		return reply(w, map[string]any{"works": works, "docs": docs, "locked": err != nil, "free": h.Lib.Free(), "views": h.ownViews(r.Context())})
	})
	on("POST /api/uploads/sort", func(w http.ResponseWriter, r *http.Request) error {
		var list []library.Entry
		if err := read(w, r, &list); err != nil {
			return err
		}
		if len(list) > 50000 {
			return bad("that's more than 50,000 files, choose a smaller folder")
		}
		s := library.Sort(list)
		h.Lib.Known(r.Context(), &s)
		return reply(w, map[string]any{"sorted": s, "free": h.Lib.Free(), "locked": !h.Vault.State().Open})
	})
	on("GET /api/uploads/{key}", func(w http.ResponseWriter, r *http.Request) error {
		size, _ := strconv.ParseInt(r.URL.Query().Get("size"), 10, 64)
		at, err := h.Lib.Offset(r.PathValue("key"), size, r.URL.Query().Get("personal") == "1")
		if err != nil {
			return err
		}
		return reply(w, map[string]int64{"at": at})
	})
	on("PUT /api/uploads/{key}", func(w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		size, _ := strconv.ParseInt(q.Get("size"), 10, 64)
		off, _ := strconv.ParseInt(q.Get("at"), 10, 64)
		personal := q.Get("personal") == "1"
		if personal && !h.Vault.State().Open {
			return vault.ErrLocked
		}
		at, err := h.Lib.Write(r.PathValue("key"), size, off, personal, r.Header.Get("X-Piece-Sha256"), http.MaxBytesReader(w, r.Body, 33<<20))
		if errors.Is(err, library.ErrOffset) {
			w.Header().Set("X-At", strconv.FormatInt(at, 10))
		}
		if err != nil {
			return err
		}
		return reply(w, map[string]int64{"at": at})
	})
	on("POST /api/uploads/{key}/finish", func(w http.ResponseWriter, r *http.Request) error {
		var b struct {
			As               string
			Work             library.Work
			Part             library.Part
			Doc              library.Doc
			Kind, Name, Chat string
			To               string
		}
		if err := read(w, r, &b); err != nil {
			return err
		}
		ctx, key := context.WithoutCancel(r.Context()), r.PathValue("key")
		id := ""
		var err error
		switch b.As {
		case "part":
			if strings.TrimSpace(b.Work.Title) == "" {
				return bad("it needs a name")
			}
			id, err = h.Lib.AddPart(ctx, key, b.Work, b.Part)
		case "beside":
			err = h.Lib.AddBeside(ctx, key, b.To, b.Kind, b.Name)
		case "doc":
			err = h.Lib.AddDoc(ctx, key, b.Doc)
		case "side":
			err = h.Lib.AddSide(key, b.Chat, b.Name)
		default:
			return bad("no such thing to finish")
		}
		if err != nil {
			return err
		}
		return reply(w, map[string]string{"id": id})
	})
	on("PATCH /api/works/{id}", func(w http.ResponseWriter, r *http.Request) error {
		var b struct {
			Quiet *bool
			Title *string
		}
		if err := read(w, r, &b); err != nil {
			return err
		}
		if b.Quiet != nil {
			if _, err := h.DB.ExecContext(r.Context(), `UPDATE works SET quiet = ? WHERE id = ?`, *b.Quiet, r.PathValue("id")); err != nil {
				return err
			}
		}
		if b.Title != nil && strings.TrimSpace(*b.Title) != "" {
			if _, err := h.DB.ExecContext(r.Context(), `UPDATE works SET title = ? WHERE id = ?`, strings.TrimSpace(*b.Title), r.PathValue("id")); err != nil {
				return err
			}
		}
		return reply(w, map[string]bool{"ok": true})
	})
	work := func(f func(context.Context, string) error) func(http.ResponseWriter, *http.Request) error {
		return func(w http.ResponseWriter, r *http.Request) error {
			if err := f(r.Context(), r.PathValue("id")); err != nil {
				return err
			}
			return reply(w, map[string]bool{"ok": true})
		}
	}
	on("DELETE /api/works/{id}", work(h.Lib.Remove))
	on("POST /api/works/{id}/restore", work(h.Lib.Restore))
	on("GET /api/docs/{id}", func(w http.ResponseWriter, r *http.Request) error {
		d, err := h.Lib.Doc(r.PathValue("id"))
		if err != nil {
			return err
		}
		from := max(num(r, "from", 0), 0)
		n := 20
		if d.Kind == "chat" {
			n = 120
		}
		s, err := h.Lib.Sections(d.ID, from, min(max(num(r, "n", n), 1), 400))
		if err != nil {
			return err
		}
		return reply(w, map[string]any{"doc": d, "sections": s})
	})
	on("GET /api/docs/{id}/find", func(w http.ResponseWriter, r *http.Request) error {
		hits, err := h.Lib.Find(r.URL.Query().Get("q"), r.PathValue("id"), false, 60)
		if err != nil {
			return err
		}
		return reply(w, map[string]any{"hits": hits})
	})
	on("POST /api/docs/{id}/{what}", func(w http.ResponseWriter, r *http.Request) error {
		if err := h.Lib.MarkDoc(r.PathValue("id"), r.PathValue("what")); err != nil {
			return err
		}
		return reply(w, map[string]bool{"ok": true})
	})
}

/* --------------------------------------------------------------------- files -- */

// Only these may be shown inside the browser. Anything else is downloaded, so an uploaded page can't run.
var inline = map[string]string{"pdf": "application/pdf", "jpg": "image/jpeg", "jpeg": "image/jpeg", "png": "image/png", "webp": "image/webp", "gif": "image/gif", "heic": "image/heic", "mp3": "audio/mpeg", "m4a": "audio/mp4", "ogg": "audio/ogg", "opus": "audio/ogg", "wav": "audio/wav", "mp4": "video/mp4", "mov": "video/mp4", "webm": "video/webm", "txt": "text/plain; charset=utf-8"}

// from serves the files of one folder by name.
func from(dir string) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		name := r.PathValue("file")
		if name != filepath.Base(name) || strings.HasPrefix(name, ".") {
			return os.ErrNotExist
		}
		p := filepath.Join(dir, name)
		if _, err := os.Stat(p); err != nil {
			return os.ErrNotExist
		}
		w.Header().Set("Cache-Control", "private, max-age=2592000")
		if strings.HasSuffix(name, ".vtt") {
			w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
		}
		http.ServeFile(w, r, p)
		return nil
	}
}

func (h *Hub) pictureRoutes(on route2) {
	serve := from(h.Pics)
	on("GET /img/{file}", func(w http.ResponseWriter, r *http.Request) error {
		// The name comes from the address of the item, so for a visitor the item has to be one they can see.
		if name := r.PathValue("file"); h.Guest && !strings.HasPrefix(name, "av-") {
			if _, err := h.DB.Item(r.Context(), strings.TrimSuffix(name, ".jpg")); err != nil {
				return err
			}
		}
		return serve(w, r)
	})
}

func (h *Hub) fileRoutes(on route2) {
	on("GET /art/{file}", from(filepath.Join(h.Lib.Dir, "art")))
	on("GET /media/{part}", func(w http.ResponseWriter, r *http.Request) error {
		p, mime, err := h.Lib.Playable(r.Context(), r.PathValue("part"))
		if err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		w.Header().Set("Content-Type", mime)
		w.Header().Set("Cache-Control", "private, max-age=86400")
		http.ServeContent(w, r, "", time.Time{}, f)
		return nil
	})
	on("GET /file/{id}", func(w http.ResponseWriter, r *http.Request) error {
		id, _, _ := strings.Cut(r.PathValue("id"), ".")
		f, name, ext, err := h.Lib.OpenDoc(id)
		if err != nil {
			return err
		}
		defer f.Close()
		how := "attachment"
		if t := inline[ext]; t != "" && r.URL.Query().Get("save") == "" {
			how = "inline"
			w.Header().Set("Content-Type", t)
		} else {
			w.Header().Set("Content-Type", "application/octet-stream")
		}
		w.Header().Set("Content-Disposition", how+`; filename*=UTF-8''`+escape(name))
		w.Header().Set("Cache-Control", "no-store")
		if ext != "pdf" {
			// The browser's own PDF reader doesn't open inside a sandbox.
			w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'")
		}
		http.ServeContent(w, r, "", time.Time{}, f)
		return nil
	})
	on("GET /radio/{id}", func(w http.ResponseWriter, r *http.Request) error {
		i, err := h.DB.Item(r.Context(), r.PathValue("id"))
		if err != nil || i.Kind != "radio" {
			return os.ErrNotExist
		}
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, i.Src, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", safehttp.Agent)
		c := *safehttp.Client
		c.Timeout = 0
		res, err := c.Do(req)
		if err != nil {
			return failure{http.StatusBadGateway, "The station isn't answering."}
		}
		defer res.Body.Close()
		t := res.Header.Get("Content-Type")
		if res.StatusCode != http.StatusOK || !strings.HasPrefix(t, "audio/") {
			return failure{http.StatusBadGateway, "The station isn't answering."}
		}
		w.Header().Set("Content-Type", t)
		w.Header().Set("Cache-Control", "no-store")
		b := make([]byte, 8<<10)
		flush := http.NewResponseController(w)
		_ = flush.SetWriteDeadline(time.Time{})
		for {
			n, err := res.Body.Read(b)
			if n > 0 {
				if _, e := w.Write(b[:n]); e != nil {
					return nil
				}
				_ = flush.Flush()
			}
			if err != nil {
				return nil
			}
		}
	})
}

func escape(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == '_' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

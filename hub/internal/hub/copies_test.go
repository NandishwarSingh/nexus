package hub

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/library"
	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
	"github.com/NandishwarSingh/nexus/hub/internal/vault"
)

const (
	testOwner = "owner@example.com"
	testHost  = "home.example.ts.net"
)

type copySite struct {
	t      *testing.T
	h      *Hub
	dir    string
	copies string
	lib    *library.Library
}

func newCopySite(t *testing.T) *copySite {
	t.Helper()
	ctx, dir := context.Background(), t.TempDir()
	db, err := store.Open(ctx, filepath.Join(dir, "nexus.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`INSERT INTO topics (id, name) VALUES ('boats', 'Boats')`); err != nil {
		t.Fatal(err)
	}
	v, err := vault.Load(ctx, filepath.Join(dir, "vault"))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	lib, err := library.New(db, v, filepath.Join(dir, "library"), filepath.Join(dir, "tmp"), log)
	if err != nil {
		t.Fatal(err)
	}
	copies := filepath.Join(dir, "copies")
	h := &Hub{DB: db, Vault: v, Log: log, Copies: copies, CopiesMost: 1 << 40}
	return &copySite{t: t, h: h, dir: dir, copies: copies, lib: lib}
}

func (s *copySite) useLib() { s.h.Lib = s.lib }

func testApp() fstest.MapFS {
	return fstest.MapFS{"index.html": {Data: []byte("<!doctype html><html lang=\"en\">app")}}
}

func (s *copySite) put(i store.Item) store.Item {
	s.t.Helper()
	ctx := context.Background()
	if i.Topic == "" {
		i.Topic = "boats"
	}
	if i.Date == 0 {
		i.Date = time.Now().Unix()
	}
	if i.URL == "" {
		i.URL = "https://example.org/" + i.ID
	}
	if _, err := s.h.DB.Put(ctx, i); err != nil {
		s.t.Fatal(err)
	}
	got, err := s.h.DB.Item(ctx, i.ID)
	if err != nil {
		s.t.Fatal(err)
	}
	return got
}

// localHTTPS serves h over TLS and points safehttp at it, so a local server can look like the internet.
func localHTTPS(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewUnstartedServer(h)
	srv.Config.ErrorLog = log.New(io.Discard, "", 0)
	srv.StartTLS()
	was := safehttp.Client
	safehttp.Client = srv.Client()
	t.Cleanup(func() {
		srv.Close()
		safehttp.Client = was
	})
	return srv
}

// quietNow moves the local clock into the quiet hours, whatever the real time is. It comes before any server
// is started: a server reads the clock's zone until it's closed, and what's set up first is put back last.
func quietNow(t *testing.T) {
	t.Helper()
	old := time.Local
	now := time.Now().UTC()
	day := now.Hour()*3600 + now.Minute()*60 + now.Second()
	time.Local = time.FixedZone("test-quiet", 5*3600-day)
	t.Cleanup(func() { time.Local = old })
}

func ownerRequest(h http.Handler, method, path string, head ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://"+testHost+path, nil)
	r.Header.Set("Tailscale-User-Login", testOwner)
	r.Header.Set("X-Forwarded-For", "100.64.0.2")
	for k := 0; k+1 < len(head); k += 2 {
		r.Header.Set(head[k], head[k+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func visitorRequest(h http.Handler, method, path string, head ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://"+testHost+":8443"+path, nil)
	r.Header.Set("X-Forwarded-For", "203.0.113.7")
	for k := 0; k+1 < len(head); k += 2 {
		r.Header.Set(head[k], head[k+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestQuietHours(t *testing.T) {
	for _, c := range []struct {
		name string
		at   time.Time
		want bool
	}{
		{"three twenty nine is not quiet", time.Date(2026, 12, 28, 3, 29, 0, 0, time.UTC), false},
		{"three thirty is quiet", time.Date(2026, 12, 28, 3, 30, 0, 0, time.UTC), true},
		{"seven fifty nine is quiet", time.Date(2026, 12, 28, 7, 59, 0, 0, time.UTC), true},
		{"eight is not quiet", time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC), false},
	} {
		if got := quiet(c.at); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func (s *copySite) withEpisode(t *testing.T) (string, string, []byte) {
	t.Helper()
	quietNow(t)
	data := make([]byte, 20<<10)
	for i := range data {
		data[i] = byte(i*31 + 7)
	}
	srv := localHTTPS(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/episode.mp3" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write(data)
	}))
	src := srv.URL + "/episode.mp3"
	s.put(store.Item{ID: "ep1", Kind: "podcast", Title: "An episode about boats", By: "Harbour Talks", Site: "harbour.example", URL: "https://harbour.example/ep1", Src: src})
	if _, err := s.h.DB.Exec(`UPDATE items SET img_state = 'ok' WHERE id = 'ep1'`); err != nil {
		t.Fatal(err)
	}
	if !s.h.nextCopy(context.Background()) {
		t.Fatal("the episode wasn't fetched")
	}
	return "ep1", src, data
}

func TestAnEpisodePlaysFromTheHubCopy(t *testing.T) {
	s := newCopySite(t)
	id, src, data := s.withEpisode(t)
	ctx := context.Background()

	var name string
	var size, at int64
	if err := s.h.DB.QueryRowContext(ctx, `SELECT copy, copy_size, copy_at FROM items WHERE id = ?`, id).Scan(&name, &size, &at); err != nil {
		t.Fatal(err)
	}
	if name != "ep1.mp3" || size != int64(len(data)) || at == 0 {
		t.Fatalf("the copy in the database: %q %d %d", name, size, at)
	}
	got, err := os.ReadFile(filepath.Join(s.copies, name))
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("the copy on disk: %d bytes, %v", len(got), err)
	}

	s.useLib()
	owner := s.h.Handler(Door{Owner: testOwner, Host: testHost}, testApp(), nil)
	w := ownerRequest(owner, "GET", "/copy/"+id, "Range", "bytes=100-199")
	if w.Code != http.StatusPartialContent {
		t.Fatalf("a range request got %d: %s", w.Code, w.Body)
	}
	if !bytes.Equal(w.Body.Bytes(), data[100:200]) {
		t.Fatalf("the range body has %d bytes", w.Body.Len())
	}
	if cr := w.Header().Get("Content-Range"); cr != fmt.Sprintf("bytes 100-199/%d", len(data)) {
		t.Errorf("Content-Range %q", cr)
	}
	if ct := w.Header().Get("Content-Type"); ct != "audio/mpeg" {
		t.Errorf("Content-Type %q", ct)
	}
	w = ownerRequest(owner, "GET", "/copy/"+id)
	if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), data) {
		t.Fatalf("the whole copy got %d with %d bytes", w.Code, w.Body.Len())
	}

	visitor := s.h.Visitors().GuestHandler(testHost, testApp(), func() bool { return true })
	w = visitorRequest(visitor, "GET", "/api/feed?n=10")
	if w.Code != http.StatusOK {
		t.Fatalf("the visitor's feed got %d: %s", w.Code, w.Body)
	}
	var feed struct {
		Items []struct{ ID, Src string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &feed); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, i := range feed.Items {
		if i.ID == id {
			found = true
			if i.Src != src {
				t.Errorf("the visitor's feed gives %q, want the original %q", i.Src, src)
			}
		}
	}
	if !found {
		t.Fatalf("the episode isn't in the visitor's feed: %+v", feed.Items)
	}
}

func TestAVisitorGetsNoCopy(t *testing.T) {
	s := newCopySite(t)
	id, _, _ := s.withEpisode(t)
	visitor := s.h.Visitors().GuestHandler(testHost, testApp(), func() bool { return true })
	w := visitorRequest(visitor, "GET", "/copy/"+id)
	if w.Code != http.StatusNotFound {
		t.Fatalf("a visitor got %d for /copy/%s", w.Code, id)
	}
	if ct := w.Header().Get("Content-Type"); strings.HasPrefix(ct, "audio/") {
		t.Fatalf("a visitor was given the audio: %q", ct)
	}
}

func TestFailedEpisodeCopiesLeaveNothingAndCountTries(t *testing.T) {
	for _, c := range []struct {
		name  string
		serve func(http.ResponseWriter, *http.Request)
	}{
		{"a wrong Content-Type", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte("this is not audio"))
		}},
		{"a body that breaks off", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "audio/mpeg")
			w.Header().Set("Content-Length", strconv.Itoa(64<<10))
			_, _ = w.Write(make([]byte, 100))
		}},
		{"a 404", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			quietNow(t)
			s := newCopySite(t)
			var hits atomic.Int32
			srv := localHTTPS(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				c.serve(w, r)
			}))
			s.put(store.Item{ID: "ep1", Kind: "podcast", Title: "An episode", URL: "https://harbour.example/ep1", Src: srv.URL + "/episode.mp3"})
			ctx := context.Background()
			for attempt := 1; attempt <= copyTries; attempt++ {
				if !s.h.nextCopy(ctx) {
					t.Fatalf("attempt %d: nothing was tried", attempt)
				}
				var name string
				var size int64
				var tries int
				if err := s.h.DB.QueryRowContext(ctx, `SELECT copy, copy_size, copy_tries FROM items WHERE id = 'ep1'`).Scan(&name, &size, &tries); err != nil {
					t.Fatal(err)
				}
				if name != "" || size != 0 || tries != attempt {
					t.Fatalf("attempt %d: copy %q size %d tries %d", attempt, name, size, tries)
				}
				entries, err := os.ReadDir(s.copies)
				if err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
				if len(entries) != 0 {
					t.Fatalf("attempt %d left files: %v", attempt, entries)
				}
				if got := hits.Load(); got != int32(attempt) {
					t.Fatalf("attempt %d: the server was asked %d times", attempt, got)
				}
			}
			if s.h.nextCopy(ctx) {
				t.Fatal("it was tried again after three tries")
			}
			if got := hits.Load(); got != copyTries {
				t.Fatalf("the server was asked %d times", got)
			}
		})
	}
}

func TestClipRefusesAnythingButARedditVideo(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	script := filepath.Join(dir, "ffmpeg")
	if err := os.WriteFile(script, []byte("#!/bin/sh\n: > \"$FFMARK\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("FFMARK", marker)
	s := newCopySite(t)
	to := filepath.Join(t.TempDir(), "out.mp4")
	for _, raw := range []string{
		"http://v.redd.it/abc",
		"https://www.reddit.com/r/boats/comments/1",
		"https://someone@v.redd.it/abc",
		"file:///etc/passwd",
		"https://v.redd.it.evil.example/x",
	} {
		t.Run(raw, func(t *testing.T) {
			if _, err := s.h.clip(context.Background(), raw, to); err == nil || !strings.Contains(err.Error(), "Reddit") {
				t.Fatalf("clip(%q) said %v", raw, err)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatalf("ffmpeg was started for %q", raw)
			}
			if _, err := os.Stat(to); !os.IsNotExist(err) {
				t.Fatalf("clip(%q) made a file", raw)
			}
		})
	}
}

func (s *copySite) putCopy(t *testing.T, id string, size, at int64, kept bool) {
	t.Helper()
	s.put(store.Item{ID: id, Kind: "podcast", Title: "Copy " + id, URL: "https://example.org/" + id})
	if err := os.MkdirAll(s.copies, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.copies, id+".mp3"), []byte("file "+id), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.h.DB.Exec(`UPDATE items SET copy = ?, copy_size = ?, copy_at = ?, kept = ? WHERE id = ?`, id+".mp3", size, at, kept, id); err != nil {
		t.Fatal(err)
	}
}

func (s *copySite) say(t *testing.T, query string, args ...any) {
	t.Helper()
	if err := s.h.Vault.With(func(db *sql.DB) error {
		_, err := db.Exec(query, args...)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestMakingRoomRemovesTheOldestAndKeepsWhatMatters(t *testing.T) {
	s := newCopySite(t)
	ctx := context.Background()
	L := int64(longCopy)
	s.h.CopiesMost = 6 * L
	for k, id := range []string{"liked", "saved", "noted", "kept", "old1", "old2", "old3", "new4"} {
		s.putCopy(t, id, L, int64(k+1), id == "kept")
	}
	s.say(t, `INSERT INTO marks (item, what, at) VALUES ('liked', 'up', 1)`)
	s.say(t, `INSERT INTO marks (item, what, at) VALUES ('saved', 'save', 1)`)
	s.say(t, `INSERT INTO notes (item, who, text, at) VALUES ('noted', 'you', 'mine', 1)`)

	if !s.h.roomForCopy(ctx) {
		t.Fatal("making room failed")
	}
	for _, id := range []string{"liked", "saved", "noted", "kept", "new4"} {
		var name string
		var size int64
		if err := s.h.DB.QueryRowContext(ctx, `SELECT copy, copy_size FROM items WHERE id = ?`, id).Scan(&name, &size); err != nil {
			t.Fatal(err)
		}
		if name != id+".mp3" || size != L {
			t.Errorf("%s was removed from the database: %q %d", id, name, size)
		}
		if _, err := os.Stat(filepath.Join(s.copies, id+".mp3")); err != nil {
			t.Errorf("%s was removed from disk: %v", id, err)
		}
	}
	for _, id := range []string{"old1", "old2", "old3"} {
		var name string
		var size int64
		var tries int
		if err := s.h.DB.QueryRowContext(ctx, `SELECT copy, copy_size, copy_tries FROM items WHERE id = ?`, id).Scan(&name, &size, &tries); err != nil {
			t.Fatal(err)
		}
		if name != "" || size != 0 || tries != copyTries {
			t.Errorf("%s wasn't let go: %q %d %d", id, name, size, tries)
		}
		if _, err := os.Stat(filepath.Join(s.copies, id+".mp3")); !os.IsNotExist(err) {
			t.Errorf("%s is still on disk", id)
		}
	}
}

func TestMakingRoomDoesNothingWhileLocked(t *testing.T) {
	s := newCopySite(t)
	ctx := context.Background()
	if err := s.h.Vault.SetPassword(ctx, "a long password"); err != nil {
		t.Fatal(err)
	}
	if err := s.h.Vault.Lock(); err != nil {
		t.Fatal(err)
	}
	L := int64(longCopy)
	s.h.CopiesMost = L
	s.putCopy(t, "a", L, 1, false)
	s.putCopy(t, "b", L, 2, false)

	if s.h.roomForCopy(ctx) {
		t.Fatal("it made room while the vault was locked")
	}
	for _, id := range []string{"a", "b"} {
		var name string
		var size int64
		if err := s.h.DB.QueryRowContext(ctx, `SELECT copy, copy_size FROM items WHERE id = ?`, id).Scan(&name, &size); err != nil {
			t.Fatal(err)
		}
		if name != id+".mp3" || size != L {
			t.Errorf("%s was removed while locked: %q %d", id, name, size)
		}
		if _, err := os.Stat(filepath.Join(s.copies, id+".mp3")); err != nil {
			t.Errorf("%s was removed from disk while locked: %v", id, err)
		}
	}
}

func TestTidyCopiesRemovesOrphansAndLeavesParts(t *testing.T) {
	s := newCopySite(t)
	s.put(store.Item{ID: "ep1", Kind: "podcast", Title: "An episode"})
	if _, err := s.h.DB.Exec(`UPDATE items SET copy = 'ep1.mp3' WHERE id = 'ep1'`); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(s.copies, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ep1.mp3", "orphan.mp3", "orphan.mp3.part"} {
		if err := os.WriteFile(filepath.Join(s.copies, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.h.tidyCopies(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		want bool
	}{
		{"ep1.mp3", true},
		{"orphan.mp3", false},
		{"orphan.mp3.part", true},
	} {
		_, err := os.Stat(filepath.Join(s.copies, c.name))
		if exists := err == nil; exists != c.want {
			t.Errorf("%s exists = %v, want %v", c.name, exists, c.want)
		}
	}
}

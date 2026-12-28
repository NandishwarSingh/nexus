package hub_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/board"
	"github.com/NandishwarSingh/nexus/hub/internal/fetch"
	"github.com/NandishwarSingh/nexus/hub/internal/graph"
	"github.com/NandishwarSingh/nexus/hub/internal/hub"
	"github.com/NandishwarSingh/nexus/hub/internal/library"
	"github.com/NandishwarSingh/nexus/hub/internal/mcpd"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
	"github.com/NandishwarSingh/nexus/hub/internal/vault"
)

const owner, host = "owner@example.com", "home.example.ts.net"

type site struct {
	t   *testing.T
	h   http.Handler
	hub *hub.Hub
	dir string
}

func open(t *testing.T) *site {
	t.Helper()
	ctx, dir := context.Background(), t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{"pics", "vault", "library", "tmp"} {
		must(os.MkdirAll(filepath.Join(dir, d), 0o700))
	}
	db, err := store.Open(ctx, filepath.Join(dir, "nexus.db"))
	must(err)
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(`INSERT INTO topics (id, name, slot) VALUES ('boats', 'Boats', 'like')`)
	must(err)
	v, err := vault.Load(ctx, filepath.Join(dir, "vault"))
	must(err)
	log := slog.New(slog.DiscardHandler)
	lib, err := library.New(db, v, filepath.Join(dir, "library"), filepath.Join(dir, "tmp"), log)
	must(err)
	g := &graph.Graph{DB: db}
	must(g.Reload(ctx))
	h := &hub.Hub{DB: db, Vault: v, Lib: lib, Graph: g, Fetch: &fetch.Fetcher{DB: db, Log: log}, Log: log, Pics: filepath.Join(dir, "pics"), Backup: filepath.Join(dir, "backup")}
	app := fstest.MapFS{"index.html": {Data: []byte("<!doctype html>app")}}
	door := hub.Door{Owner: owner, Host: host, Deny: []string{"100.64.0.9"}, Token: "helper-token"}
	return &site{t, h.Handler(door, app, mcpd.Handler(h, "test")), h, dir}
}

// ask sends one request as the owner. Extra headers come in pairs; an empty value takes one away.
func (s *site) ask(method, path string, body any, head ...string) *httptest.ResponseRecorder {
	s.t.Helper()
	var r io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		r = bytes.NewReader(b)
	default:
		j, err := json.Marshal(b)
		if err != nil {
			s.t.Fatal(err)
		}
		r = bytes.NewReader(j)
	}
	q := httptest.NewRequest(method, "http://"+host+path, r)
	q.Header.Set("Tailscale-User-Login", owner)
	q.Header.Set("X-Forwarded-For", "100.64.0.2")
	for k := 0; k+1 < len(head); k += 2 {
		switch {
		case head[k] == "Host":
			q.Host = head[k+1]
		case head[k+1] == "":
			q.Header.Del(head[k])
		default:
			q.Header.Set(head[k], head[k+1])
		}
	}
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, q)
	return w
}

func (s *site) want(code int, w *httptest.ResponseRecorder) string {
	s.t.Helper()
	if w.Code != code {
		s.t.Fatalf("got %d, want %d: %s", w.Code, code, w.Body)
	}
	return w.Body.String()
}

// send uploads b in pieces the way the app does.
func (s *site) send(key string, b []byte, personal bool, piece int) {
	s.t.Helper()
	for at := 0; at < len(b); at += piece {
		p := b[at:min(at+piece, len(b))]
		sum := sha256.Sum256(p)
		s.want(200, s.ask("PUT", fmt.Sprintf("/api/uploads/%s?size=%d&at=%d&personal=%d", key, len(b), at, map[bool]int{true: 1}[personal]), p, "X-Piece-Sha256", hex.EncodeToString(sum[:])))
	}
}

func key(n int) string { return fmt.Sprintf("%032x", n) }

func TestWhoGetsIn(t *testing.T) {
	s := open(t)
	for _, c := range []struct {
		name string
		path string
		code int
		head []string
	}{
		{"the owner", "/api/vault", 200, nil},
		{"the owner, written differently", "/api/vault", 200, []string{"Tailscale-User-Login", "Owner@Example.com"}},
		{"nobody", "/api/vault", 403, []string{"Tailscale-User-Login", ""}},
		{"someone else", "/api/vault", 403, []string{"Tailscale-User-Login", "other@example.com"}},
		{"a machine that may not", "/api/vault", 403, []string{"X-Forwarded-For", "100.64.0.9"}},
		{"another name for this machine", "/api/vault", 403, []string{"Host", "evil.example"}},
		{"the app itself needs the door too", "/", 403, []string{"Tailscale-User-Login", ""}},
		{"a helper outside the tools", "/api/vault", 403, []string{"Tailscale-User-Login", "", "Authorization", "Bearer helper-token"}},
		{"a wrong helper", "/mcp", 403, []string{"Tailscale-User-Login", "", "Authorization", "Bearer guess"}},
		{"whether it's up", "/healthz", 200, []string{"Tailscale-User-Login", ""}},
	} {
		if w := s.ask("GET", c.path, nil, c.head...); w.Code != c.code {
			t.Errorf("%s: got %d, want %d", c.name, w.Code, c.code)
		}
	}
}

func TestAnotherSiteCantChangeAnything(t *testing.T) {
	s := open(t)
	s.want(403, s.ask("POST", "/api/vault/password", map[string]string{"next": "a long password"}, "Sec-Fetch-Site", "cross-site"))
	s.want(403, s.ask("POST", "/api/vault/password", map[string]string{"next": "a long password"}, "Origin", "https://evil.example"))
	if s.hub.Vault.State().Password {
		t.Fatal("another site set the password")
	}
}

func TestLocking(t *testing.T) {
	s := open(t)
	s.want(400, s.ask("POST", "/api/vault/lock", nil))
	s.want(400, s.ask("POST", "/api/vault/password", map[string]string{"next": "short"}))
	s.want(200, s.ask("POST", "/api/vault/password", map[string]string{"next": "a long password"}))
	s.want(200, s.ask("POST", "/api/vault/lock", nil))
	s.want(423, s.ask("PUT", "/api/uploads/"+key(1)+"?size=1&at=0&personal=1", []byte("x")))
	s.want(423, s.ask("GET", "/api/docs/any", nil))
	for range 5 {
		s.want(403, s.ask("POST", "/api/vault/unlock", map[string]string{"password": "a wrong password"}))
	}
	s.want(429, s.ask("POST", "/api/vault/unlock", map[string]string{"password": "a long password"}))
	if s.hub.Vault.State().Open {
		t.Fatal("it opened while it should be waiting")
	}
}

func TestUploadsCarryOnWhereTheyStopped(t *testing.T) {
	s := open(t)
	b := bytes.Repeat([]byte("a boat on the river. "), 300)
	path := "/api/uploads/" + key(2) + fmt.Sprintf("?size=%d", len(b))
	s.want(400, s.ask("PUT", path+"&at=0", b[:1000], "X-Piece-Sha256", strings.Repeat("0", 64)))
	if got := s.want(200, s.ask("GET", path, nil)); got != "{\"at\":0}\n" {
		t.Fatalf("a piece with a wrong checksum was kept: %s", got)
	}
	s.want(200, s.ask("PUT", path+"&at=0", b[:1000]))
	if w := s.ask("PUT", path+"&at=3000", b[3000:]); w.Code != 409 || w.Header().Get("X-At") != "1000" {
		t.Fatalf("a gap: got %d at %q", w.Code, w.Header().Get("X-At"))
	}
	if got := s.want(200, s.ask("GET", path, nil)); got != "{\"at\":1000}\n" {
		t.Fatalf("it should carry on at 1000: %s", got)
	}
	for _, bad := range []string{"..%2f..%2fetc", "ABC", strings.Repeat("g", 32)} {
		if w := s.ask("PUT", "/api/uploads/"+bad+"?size=1&at=0", []byte("x")); w.Code == 200 {
			t.Errorf("took a file called %q", bad)
		}
	}
}

const secret = "the deposit comes back in march"

func (s *site) addNote(n int, name string) string {
	s.t.Helper()
	b := []byte(fmt.Sprintf("Agreement %d for the boat house.\n\n%s\n", n, secret))
	s.send(key(n), b, true, 20)
	s.want(200, s.ask("POST", "/api/uploads/"+key(n)+"/finish", map[string]any{"as": "doc", "doc": map[string]any{"kind": "document", "title": name, "size": len(b), "file": map[string]any{"path": "papers/" + name, "size": len(b)}}}))
	docs, err := s.hub.Lib.Docs(false)
	if err != nil {
		s.t.Fatal(err)
	}
	for _, d := range docs {
		if d.Title == name {
			return d.ID
		}
	}
	s.t.Fatalf("%s isn't there: %+v", name, docs)
	return ""
}

func TestPersonalFilesNeverLieOpenOnTheDisk(t *testing.T) {
	s := open(t)
	id := s.addNote(3, "boat house.txt")
	if got := s.want(200, s.ask("GET", "/api/docs/"+id+"/find?q=deposit", nil)); !strings.Contains(got, "deposit") {
		t.Fatalf("it can't be searched: %s", got)
	}
	n := 0
	err := filepath.WalkDir(s.dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		n++
		b, err := os.ReadFile(p)
		if bytes.Contains(b, []byte("deposit")) || bytes.Contains(b, []byte("boat house")) {
			t.Errorf("%s holds words of a personal file", p)
		}
		return err
	})
	if err != nil || n < 4 {
		t.Fatalf("looked at %d files: %v", n, err)
	}
}

func TestAnUploadedPageCantRun(t *testing.T) {
	s := open(t)
	b := []byte("<!doctype html><script>fetch('/api/vault/lock', {method: 'POST'})</script><p>A saved page about boats.</p>")
	s.send(key(4), b, true, 1<<20)
	s.want(200, s.ask("POST", "/api/uploads/"+key(4)+"/finish", map[string]any{"as": "doc", "doc": map[string]any{"kind": "document", "title": "page.html", "size": len(b), "file": map[string]any{"path": "page.html", "size": len(b)}}}))
	docs, err := s.hub.Lib.Docs(false)
	if err != nil || len(docs) != 1 {
		t.Fatal(docs, err)
	}
	w := s.ask("GET", "/file/"+docs[0].ID, nil)
	s.want(200, w)
	if c := w.Header().Get("Content-Disposition"); !strings.HasPrefix(c, "attachment") || strings.Contains(w.Header().Get("Content-Type"), "html") {
		t.Fatalf("it would open in the browser: %q %q", c, w.Header().Get("Content-Type"))
	}
}

// tool calls one of the assistant tools the way Claude Code does.
func (s *site) tool(name string, args any) (text string, failed bool) {
	s.t.Helper()
	w := s.ask("POST", "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}},
		"Tailscale-User-Login", "", "Authorization", "Bearer helper-token", "Content-Type", "application/json", "Accept", "application/json, text/event-stream", "User-Agent", "claude-code/2.1", "MCP-Protocol-Version", "2025-06-18")
	var out struct {
		Error  *struct{ Message string }
		Result struct {
			IsError bool
			Content []struct{ Text string }
		}
	}
	if err := json.Unmarshal([]byte(s.want(200, w)), &out); err != nil {
		s.t.Fatal(err)
	}
	if out.Error != nil {
		return out.Error.Message, true
	}
	for _, c := range out.Result.Content {
		text += c.Text
	}
	return text, out.Result.IsError
}

func TestWhatAssistantsMayRead(t *testing.T) {
	s := open(t)
	id := s.addNote(5, "boat house.txt")
	closed := s.addNote(6, "diary.txt")
	s.want(200, s.ask("POST", "/api/docs/"+closed+"/close", nil))

	if text, failed := s.tool("search_files", map[string]string{"query": "deposit"}); failed || !strings.Contains(text, id) || strings.Contains(text, closed) {
		t.Fatalf("search: %v %s", failed, text)
	}
	if text, failed := s.tool("read_file", map[string]any{"id": id}); failed || !strings.Contains(text, secret) {
		t.Fatalf("read: %v %s", failed, text)
	}
	if text, failed := s.tool("read_file", map[string]any{"id": closed}); !failed || strings.Contains(text, secret) {
		t.Fatalf("read a file that's closed to assistants: %s", text)
	}
	if text, _ := s.tool("list_files", map[string]any{}); strings.Contains(text, "diary") {
		t.Fatalf("listed a file that's closed to assistants: %s", text)
	}
	if got := s.want(200, s.ask("GET", "/api/reads", nil)); !strings.Contains(got, "claude-code") || !strings.Contains(got, id) {
		t.Fatalf("the reading wasn't written down: %s", got)
	}

	s.want(200, s.ask("PUT", "/api/prefs/mcp", map[string]string{"value": "off"}))
	if text, failed := s.tool("read_file", map[string]any{"id": id}); !failed || strings.Contains(text, secret) {
		t.Fatalf("read with the switch off: %s", text)
	}
	s.want(200, s.ask("PUT", "/api/prefs/mcp", map[string]string{"value": "on"}))
	s.want(200, s.ask("POST", "/api/vault/password", map[string]string{"next": "a long password"}))
	s.want(200, s.ask("POST", "/api/vault/lock", nil))
	for _, name := range []string{"list_files", "search_files", "read_file"} {
		if text, failed := s.tool(name, map[string]any{"id": id, "query": "deposit"}); !failed && strings.Contains(text, id) {
			t.Errorf("%s answered while locked: %s", name, text)
		}
	}
}

func TestMarksSurviveLockingAndOpening(t *testing.T) {
	s := open(t)
	_, err := s.hub.DB.Put(context.Background(), store.Item{Kind: "article", Title: "A boat race", URL: "https://example.org/race", Topic: "boats", Site: "example.org", Date: 1})
	if err != nil {
		t.Fatal(err)
	}
	l, err := s.hub.DB.Items(context.Background(), "")
	if err != nil || len(l) != 1 {
		t.Fatal(l, err)
	}
	s.want(200, s.ask("PUT", "/api/marks/"+l[0].ID+"/save", nil))
	s.want(200, s.ask("POST", "/api/vault/password", map[string]string{"next": "a long password"}))
	s.want(200, s.ask("POST", "/api/vault/lock", nil))
	s.want(423, s.ask("GET", "/api/lists/saved", nil))
	s.want(200, s.ask("POST", "/api/vault/unlock", map[string]string{"password": "a long password"}))
	if got := s.want(200, s.ask("GET", "/api/lists/saved", nil)); !strings.Contains(got, "A boat race") {
		t.Fatalf("what was saved is gone: %s", got)
	}
}

func TestTheBoardIsTheEverydayKey(t *testing.T) {
	s := open(t)
	fake, b := board.NewFake()
	s.hub.Board = b
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var watch sync.WaitGroup
	watch.Go(func() { s.hub.WatchBoard(ctx, 10*time.Millisecond) })
	becomes := func(open bool, when string) {
		t.Helper()
		for range 300 {
			if s.hub.Vault.State().Open == open {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("%s: open is still %v", when, !open)
	}

	s.want(400, s.ask("POST", "/api/vault/board", nil)) // no password yet
	s.want(200, s.ask("POST", "/api/vault/password", map[string]string{"next": "a long password"}))
	s.want(200, s.ask("POST", "/api/vault/board", nil))

	fake.Pull(true)
	becomes(false, "pulled")
	s.want(409, s.ask("POST", "/api/vault/board/open", nil))
	fake.Pull(false)
	becomes(true, "plugged in again")

	s.want(200, s.ask("POST", "/api/vault/lock", nil))
	time.Sleep(100 * time.Millisecond)
	if s.hub.Vault.State().Open {
		t.Fatal("it opened again by itself after it was locked by hand")
	}
	s.want(200, s.ask("POST", "/api/vault/board/open", nil))

	// Another board, and then none at all: the password still opens it.
	s.want(200, s.ask("POST", "/api/vault/lock", nil))
	stop()
	watch.Wait()
	_, other := board.NewFake()
	s.hub.Board = other
	s.want(409, s.ask("POST", "/api/vault/board/open", nil))
	s.want(200, s.ask("POST", "/api/vault/unlock", map[string]string{"password": "a long password"}))
	s.want(200, s.ask("DELETE", "/api/vault/board", nil))
	if s.hub.Vault.State().Board {
		t.Fatal("the board is still a way in")
	}
}

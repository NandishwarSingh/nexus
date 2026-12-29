package mcpd_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/fetch"
	"github.com/NandishwarSingh/nexus/hub/internal/graph"
	"github.com/NandishwarSingh/nexus/hub/internal/hub"
	"github.com/NandishwarSingh/nexus/hub/internal/library"
	"github.com/NandishwarSingh/nexus/hub/internal/mcpd"
	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
	"github.com/NandishwarSingh/nexus/hub/internal/vault"
)

type site struct {
	t   *testing.T
	ctx context.Context
	hub *hub.Hub
	h   http.Handler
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
	return &site{t: t, ctx: ctx, hub: h, h: mcpd.Handler(h, "test")}
}

func (s *site) post(body []byte) *httptest.ResponseRecorder {
	s.t.Helper()
	r := httptest.NewRequest("POST", "http://home.example.ts.net/mcp", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("User-Agent", "claude-code/2.1")
	r.Header.Set("MCP-Protocol-Version", "2025-06-18")
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, r)
	return w
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcReply struct {
	Error  *rpcError       `json:"error"`
	Result json.RawMessage `json:"result"`
}

func (s *site) rpcPost(method string, params any) *httptest.ResponseRecorder {
	s.t.Helper()
	b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	if err != nil {
		s.t.Fatal(err)
	}
	return s.post(b)
}

func (s *site) rpc(method string, params any) rpcReply {
	s.t.Helper()
	w := s.rpcPost(method, params)
	if w.Code != http.StatusOK {
		s.t.Fatalf("%s: got %d: %s", method, w.Code, w.Body)
	}
	var r rpcReply
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		s.t.Fatalf("%s: response isn't JSON: %q: %v", method, w.Body.String(), err)
	}
	return r
}

type toolInfo struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Annotations *struct {
		ReadOnlyHint bool `json:"readOnlyHint"`
	} `json:"annotations"`
}

func (s *site) tools() []toolInfo {
	s.t.Helper()
	r := s.rpc("tools/list", map[string]any{})
	if r.Error != nil {
		s.t.Fatalf("tools/list: %s", r.Error.Message)
	}
	var res struct {
		Tools []toolInfo `json:"tools"`
	}
	if err := json.Unmarshal(r.Result, &res); err != nil {
		s.t.Fatal(err)
	}
	return res.Tools
}

type callResult struct {
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent"`
	IsError           bool            `json:"isError"`
}

func (s *site) call(name string, args any) (callResult, string, bool) {
	s.t.Helper()
	r := s.rpc("tools/call", map[string]any{"name": name, "arguments": args})
	if r.Error != nil {
		return callResult{}, r.Error.Message, true
	}
	var res callResult
	if err := json.Unmarshal(r.Result, &res); err != nil {
		s.t.Fatalf("%s: result isn't JSON: %v: %s", name, err, r.Result)
	}
	var text strings.Builder
	for _, c := range res.Content {
		text.WriteString(c.Text)
	}
	return res, text.String(), res.IsError
}

func decodeOut[T any](t *testing.T, res callResult) T {
	t.Helper()
	var out T
	if len(res.StructuredContent) == 0 {
		t.Fatal("the tool gave no structured output")
	}
	if err := json.Unmarshal(res.StructuredContent, &out); err != nil {
		t.Fatalf("output isn't JSON: %v: %s", err, res.StructuredContent)
	}
	return out
}

var publicTables = []string{"nodes", "links", "topics", "sources", "items"}

func dump(t *testing.T, db *sql.DB, tables ...string) string {
	t.Helper()
	var out strings.Builder
	for _, table := range tables {
		rows, err := db.Query(`SELECT * FROM ` + table)
		if err != nil {
			t.Fatalf("rows of %s: %v", table, err)
		}
		cols, err := rows.Columns()
		if err != nil {
			rows.Close()
			t.Fatal(err)
		}
		v := make([]any, len(cols))
		p := make([]any, len(cols))
		for k := range v {
			p[k] = &v[k]
		}
		var lines []string
		for rows.Next() {
			if err := rows.Scan(p...); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			j, err := json.Marshal(v)
			if err != nil {
				rows.Close()
				t.Fatal(err)
			}
			lines = append(lines, string(j))
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		rows.Close()
		sort.Strings(lines)
		out.WriteString("table " + table + "\n")
		for _, line := range lines {
			out.WriteString(line)
			out.WriteByte('\n')
		}
	}
	return out.String()
}

func (s *site) state(tables ...string) string {
	s.t.Helper()
	if len(tables) == 0 {
		tables = publicTables
	}
	return dump(s.t, s.hub.DB.DB, tables...)
}

func (s *site) vaultState(tables ...string) string {
	s.t.Helper()
	var out string
	err := s.hub.Vault.With(func(db *sql.DB) error {
		out = dump(s.t, db, tables...)
		return nil
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return out
}

func (s *site) exec(q string, args ...any) {
	s.t.Helper()
	if _, err := s.hub.DB.ExecContext(s.ctx, q, args...); err != nil {
		s.t.Fatal(err)
	}
}

func (s *site) vexec(q string, args ...any) {
	s.t.Helper()
	err := s.hub.Vault.With(func(db *sql.DB) error {
		_, err := db.ExecContext(s.ctx, q, args...)
		return err
	})
	if err != nil {
		s.t.Fatal(err)
	}
}

func (s *site) reload() {
	s.t.Helper()
	if err := s.hub.Graph.Reload(s.ctx); err != nil {
		s.t.Fatal(err)
	}
}

// quietFetch keeps a source check from going out to the internet or touching the real rows.
func (s *site) quietFetch() {
	s.t.Helper()
	db, err := store.Open(s.ctx, filepath.Join(s.t.TempDir(), "quiet.db"))
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() { db.Close() })
	s.hub.Fetch.DB = db
}

type pageTrip func(*http.Request) (*http.Response, error)

func (f pageTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// fakePage answers every web page request with this HTML instead of going out.
func (s *site) fakePage(html string) {
	s.t.Helper()
	old := safehttp.Client.Transport
	safehttp.Client.Transport = pageTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     http.Header{"Content-Type": {"text/html; charset=utf-8"}},
			Body:       io.NopCloser(strings.NewReader(html)),
			Request:    r,
		}, nil
	})
	s.t.Cleanup(func() { safehttp.Client.Transport = old })
}

// fakeWikidata answers lookup requests with one thing and one link between them.
func (s *site) fakeWikidata() {
	s.t.Helper()
	const entities = `{"Entities":{"Q123":{"ID":"Q123","Labels":{"en":{"Value":"New Thing"}},"Descriptions":{"en":{"Value":"a thing"}},"Claims":{"P57":[{"Rank":"normal","Mainsnak":{"Datavalue":{"Value":{"ID":"Q456"}}}}]}},"Q456":{"ID":"Q456","Labels":{"en":{"Value":"Other Thing"}},"Descriptions":{"en":{"Value":"other"}},"Claims":{}}}}`
	const search = `{"Search":[{"ID":"Q123","Label":"New Thing","Description":"a thing"}]}`
	const sparql = `{"results":{"bindings":[]}}`
	const which = `{"results":{"bindings":[{"i":{"value":"http://www.wikidata.org/entity/Q123"},"s":{"value":"3"}}]}}`
	const names = `{"results":{"bindings":[{"i":{"value":"http://www.wikidata.org/entity/Q456"},"l":{"value":"Other Thing"},"d":{"value":"other"}}]}}`
	old := safehttp.Client.Transport
	safehttp.Client.Transport = pageTrip(func(r *http.Request) (*http.Response, error) {
		body := entities
		if r.URL.Host == "query.wikidata.org" {
			body = sparql
			if q, _ := io.ReadAll(r.Body); strings.Contains(string(q), "description") {
				body = names
			} else if strings.Contains(string(q), "DISTINCT") {
				body = which
			}
		} else if r.URL.Query().Get("action") == "wbsearchentities" {
			body = search
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Status:     "200 OK",
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    r,
		}, nil
	})
	s.t.Cleanup(func() { safehttp.Client.Transport = old })
}

func (s *site) setPref(k, v string) {
	s.t.Helper()
	s.vexec(`INSERT INTO prefs (k, v) VALUES (?, ?) ON CONFLICT (k) DO UPDATE SET v = excluded.v`, k, v)
}

func (s *site) lock() {
	s.t.Helper()
	if err := s.hub.Vault.SetPassword(s.ctx, "a long password"); err != nil {
		s.t.Fatal(err)
	}
	if err := s.hub.Vault.Lock(); err != nil {
		s.t.Fatal(err)
	}
	if s.hub.Vault.State().Open {
		s.t.Fatal("the vault is still open")
	}
}

// fixture puts one of each row a changing tool may touch into a fresh site.
func (s *site) fixture() {
	s.t.Helper()
	now := time.Now().Unix()
	s.exec(`INSERT INTO sources (id, kind, url, title, topic, found_by) VALUES (1, 'feed', 'https://feed.example/a', 'Boat Feed', 'boats', 'owner')`)
	s.exec(`INSERT INTO items (id, source, topic, kind, title, url, date, added, fit, refused, read_state) VALUES ('offer1', 1, 'boats', 'article', 'A giveaway for boats', 'https://example.org/offer1', ?, ?, 0, ?, 'read')`, now, now, "It's an advert")
	s.exec(`INSERT INTO items (id, source, topic, kind, title, url, date, added, fit, read_state) VALUES ('story1', 1, 'boats', 'article', 'A boat story', 'https://example.org/story1', ?, ?, 1, 'read')`, now, now)
	s.exec(`INSERT INTO nodes (id, label, kind) VALUES ('n-quiet', 'Quiet Harbor', 'Band'), ('n-street', 'Loud Harbor Street', 'Place')`)
	s.exec(`INSERT INTO links (a, b, how, source, found) VALUES ('n-quiet', 'n-street', 'named after', 'https://example.org/note', ?)`, now)
	s.exec(`INSERT INTO works (id, kind, title, by, year, added) VALUES ('work1', 'film', 'Old Film', 'Old Maker', 2000, ?)`, now)
	s.reload()
}

func (s *site) listFiles() []struct {
	ID    string `json:"id"`
	Title string `json:"title"`
} {
	s.t.Helper()
	res, text, failed := s.call("list_files", map[string]any{})
	if failed {
		s.t.Fatalf("list_files: %s", text)
	}
	var out struct {
		Files []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"files"`
	}
	if err := json.Unmarshal(res.StructuredContent, &out); err != nil {
		s.t.Fatalf("list_files output: %v", err)
	}
	return out.Files
}

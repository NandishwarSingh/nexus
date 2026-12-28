package hub_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

func (s *site) visit(h http.Handler, method, path string, head ...string) *httptest.ResponseRecorder {
	s.t.Helper()
	r := httptest.NewRequest(method, "http://home.example.ts.net:8443"+path, strings.NewReader("{}"))
	r.Header.Set("X-Forwarded-For", "203.0.113.7")
	for k := 0; k+1 < len(head); k += 2 {
		if head[k] == "Host" {
			r.Host = head[k+1]
		} else {
			r.Header.Set(head[k], head[k+1])
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestVisitorsOnlySeeWhatIsOpen(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	s.want(200, s.ask("POST", "/api/vault/password", map[string]string{"next": "a long password"}))
	if _, err := s.hub.DB.Exec(`UPDATE topics SET about = 'Things that float'; INSERT INTO sources (id, kind, url, topic) VALUES (1, 'feed', 'https://a.example/feed', 'boats')`); err != nil {
		t.Fatal(err)
	}
	put := func(id, title string, src bool) {
		t.Helper()
		i := store.Item{ID: id, Topic: "boats", Kind: "article", Title: title, URL: "https://a.example/" + id, Source: sql.NullInt64{Int64: 1, Valid: src}, Kept: !src, Date: time.Now().Unix()}
		if _, err := s.hub.DB.Put(ctx, i); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(s.hub.Pics, id+".jpg"), []byte("picture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("open1", "A boat race", true)
	put("advert", "A boat giveaway", true)
	put("mine1", "A page the owner pasted", false)
	// A topic that says something about the owner. One of its posts is about a thing on the open map.
	if _, err := s.hub.DB.Exec(`INSERT INTO topics (id, name, private) VALUES ('campus', 'Hidden College', 1); INSERT INTO sources (id, kind, url, title, topic) VALUES (2, 'reddit', 'https://reddit.com/r/hiddencollege', 'r/hiddencollege', 'campus')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.hub.DB.Put(ctx, store.Item{ID: "campus1", Topic: "campus", Kind: "post", Net: "Reddit", By: "r/hiddencollege", Title: "A boat on the campus lake", URL: "https://reddit.com/r/hiddencollege/comments/1", Likes: 900, Source: sql.NullInt64{Int64: 2, Valid: true}, Date: time.Now().Unix()}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.hub.Pics, "campus1.jpg"), []byte("picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.hub.DB.Exec(`UPDATE items SET read_state = 'read', img_state = 'none'; UPDATE items SET mine = 1, why = 'You added this yourself.' WHERE id = 'mine1';
		UPDATE items SET img_state = 'ok' WHERE id = 'campus1'; INSERT INTO nodes (id, label, topic) VALUES ('boat', 'Boat', 'boats'); INSERT INTO mentions (item, node) VALUES ('campus1', 'boat')`); err != nil {
		t.Fatal(err)
	}
	if err := s.hub.Graph.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.hub.DB.Judge(ctx, 0); err != nil {
		t.Fatal(err)
	}
	s.want(200, s.ask("PUT", "/api/marks/open1/up", nil))
	s.want(200, s.ask("POST", "/api/items/open1/notes", map[string]string{"Text": "my own words"}))

	if b := s.want(200, s.ask("GET", "/api/boot", nil)); !strings.Contains(b, "Hidden College") || !strings.Contains(b, "A boat on the campus lake") {
		t.Fatal("the owner doesn't see the private topic")
	}

	let := true
	h := s.hub.Visitors().GuestHandler(host, fstest.MapFS{"index.html": {Data: []byte("<!doctype html><html lang=\"en\">app")}}, func() bool { return let })

	for _, p := range []string{"/api/boot", "/api/feed", "/api/items?topic=boats", "/api/items/open1", "/api/search?q=boat", "/api/search?q=campus", "/api/items?topic=campus", "/api/items?group=posts", "/api/map", "/api/map/boat"} {
		w := s.visit(h, "GET", p)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", p, w.Code, w.Body)
		}
		for _, bad := range []string{"my own words", "pasted", "giveaway", "you added", `"votes":{"open1"`, `"password":true`, `"open":true`, "on your list", "you like", "campus", "college"} {
			if strings.Contains(strings.ToLower(w.Body.String()), strings.ToLower(bad)) {
				t.Errorf("%s shows a visitor %q", p, bad)
			}
		}
	}
	var b struct {
		Guest bool
		Feed  struct{ Items []struct{ ID string } }
	}
	if err := json.Unmarshal(s.visit(h, "GET", "/api/boot").Body.Bytes(), &b); err != nil || !b.Guest || len(b.Feed.Items) != 1 {
		t.Fatalf("a visitor's feed: %+v %v", b, err)
	}
	for _, p := range []string{"/api/items/mine1", "/api/items/campus1", "/img/campus1.jpg", "/api/items/advert", "/img/mine1.jpg", "/img/advert.jpg", "/api/status", "/api/door", "/api/library", "/api/talk", "/api/lists/history", "/api/vault", "/api/uploads", "/media/x", "/file/x", "/art/x", "/radio/x"} {
		if w := s.visit(h, "GET", p); w.Code != 404 && !strings.Contains(w.Body.String(), "<html data-guest lang=\"en\">app") {
			t.Errorf("a visitor got %d from %s: %s", w.Code, p, w.Body)
		}
	}
	s.want(200, s.visit(h, "GET", "/img/open1.jpg"))
	if b := s.visit(h, "GET", "/").Body.String(); !strings.Contains(b, "<html data-guest ") {
		t.Errorf("the app doesn't know a visitor is looking: %s", b)
	}
	if b := s.ask("GET", "/", nil).Body.String(); strings.Contains(b, "data-guest") {
		t.Error("the owner is taken for a visitor")
	}
	for _, x := range [][2]string{{"PUT", "/api/marks/open1/up"}, {"POST", "/api/talk"}, {"POST", "/api/links"}, {"PUT", "/api/guests"}, {"POST", "/api/door/advert"}, {"PATCH", "/api/topics/boats"}, {"POST", "/api/vault/open"}, {"POST", "/mcp"}, {"DELETE", "/api/items/open1"}} {
		// Saying one is the owner changes nothing here.
		if w := s.visit(h, x[0], x[1], "Tailscale-User-Login", owner, "Authorization", "Bearer helper-token"); w.Code != 404 && w.Code != 405 {
			t.Errorf("a visitor got %d from %s %s", w.Code, x[0], x[1])
		}
	}
	if w := s.visit(h, "GET", "/api/boot", "Host", "elsewhere.example"); w.Code != 404 {
		t.Errorf("another name got %d", w.Code)
	}
	let = false
	if w := s.visit(h, "GET", "/api/boot"); w.Code != 404 {
		t.Errorf("closed, and it still answers with %d", w.Code)
	}
	let = true
	busy := 0
	for range 400 {
		if s.visit(h, "GET", "/robots.txt", "X-Forwarded-For", "198.51.100.9").Code == http.StatusTooManyRequests {
			busy++
		}
	}
	if busy < 100 {
		t.Errorf("only %d of 400 quick requests were held back", busy)
	}
	if w := s.visit(h, "GET", "/robots.txt"); w.Code != 200 {
		t.Errorf("one busy visitor shut out another: %d", w.Code)
	}
}

type critic struct {
	say   string
	asked []string
}

func (c *critic) Ready(context.Context) bool                          { return true }
func (c *critic) Ask(context.Context, string, string) (string, error) { return "", nil }
func (c *critic) Opinion(_ context.Context, how, q string) (string, error) {
	c.asked = append(c.asked, q)
	return c.say, nil
}
func (c *critic) Think(ctx context.Context, how, q string) (string, error) {
	return c.Opinion(ctx, how, q)
}

func TestTheReaderTurnsDullThingsAway(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	if _, err := s.hub.DB.Exec(`INSERT INTO sources (id, kind, url, topic) VALUES (1, 'feed', 'https://a.example/feed', 'boats')`); err != nil {
		t.Fatal(err)
	}
	for k := range 4 {
		if _, err := s.hub.DB.Put(ctx, store.Item{ID: fmt.Sprintf("i%d", k), Topic: "boats", Kind: "article", Title: fmt.Sprintf("Boat story %d", k), URL: fmt.Sprintf("https://a.example/%d", k), Source: sql.NullInt64{Int64: 1, Valid: true}}); err != nil {
			t.Fatal(err)
		}
	}
	c := &critic{say: "Here you go:\n" + `[{"id":"i0","in":true},{"id":"i1","in":false,"why":"A dull list of parts"},{"id":"i2","in":false,"why":""},{"id":"somebody-else","in":false,"why":"x"}]`}
	s.hub.Asker = c
	s.hub.DB.Asks.Store(true)
	if err := s.hub.DB.Judge(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if l, _ := s.hub.DB.Items(ctx, `WHERE topic = 'boats'`); len(l) != 0 {
		t.Fatalf("%d came in before they were read", len(l))
	}
	s.hub.ReadNew(ctx)
	if len(c.asked) != 1 || !strings.Contains(c.asked[0], "Boat story 3") {
		t.Fatalf("asked %q", c.asked)
	}
	l, _ := s.hub.DB.Items(ctx, `WHERE topic = 'boats'`)
	if len(l) != 1 || l[0].ID != "i0" {
		t.Fatalf("in: %+v", l)
	}
	var r struct {
		In, Out, Waiting int
		Items            []struct{ ID, Why string }
	}
	if err := json.Unmarshal([]byte(s.want(200, s.ask("GET", "/api/door", nil))), &r); err != nil || r.In != 1 || r.Out != 2 || r.Waiting != 1 {
		t.Fatalf("the door says %+v (%v)", r, err)
	}
	s.want(200, s.ask("POST", "/api/door/i1", nil))
	if l, _ := s.hub.DB.Items(ctx, `WHERE topic = 'boats'`); len(l) != 2 {
		t.Fatalf("let one in, and there are %d", len(l))
	}
	// Not again so soon: the owner's own questions come first.
	s.hub.ReadNew(ctx)
	if len(c.asked) != 1 {
		t.Fatal("it asked twice in a row")
	}
}

func TestTheReaderHearsAboutPicturesItCantSee(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	if _, err := s.hub.DB.Exec(`INSERT INTO sources (id, kind, url, topic) VALUES (1, 'reddit', 'https://reddit.com/r/boats', 'boats')`); err != nil {
		t.Fatal(err)
	}
	put := func(k int) {
		t.Helper()
		if _, err := s.hub.DB.Put(ctx, store.Item{ID: fmt.Sprintf("p%d", k), Topic: "boats", Kind: "post", Net: "Reddit", Title: fmt.Sprintf("Real %d", k), Img: "https://i.example/a.jpg", URL: fmt.Sprintf("https://reddit.com/r/boats/comments/%d", k), Likes: 900, Date: time.Now().Add(-30 * time.Hour).Unix(), Source: sql.NullInt64{Int64: 1, Valid: true}, Comments: []store.Comment{{Who: "gil", Text: "The captain's face"}}}); err != nil {
			t.Fatal(err)
		}
	}
	c := &critic{say: `[]`}
	s.hub.Asker = c
	s.hub.DB.Asks.Store(true)
	for k := range 14 {
		put(k)
	}
	if err := s.hub.DB.Judge(ctx, 0); err != nil {
		t.Fatal(err)
	}
	s.hub.ReadNew(ctx)
	if len(c.asked) != 1 || !strings.Contains(c.asked[0], `"likes":900,"shows":"a picture","said":["The captain's face"]`) {
		t.Fatalf("asked %q", c.asked)
	}
	ago := func(d time.Duration) {
		t.Helper()
		if err := s.hub.DB.SetMeta(ctx, "read", time.Now().Add(-d).Format(time.RFC3339)); err != nil {
			t.Fatal(err)
		}
	}
	// A few can wait for two hours. A pile can't, but it still takes a breath in between.
	ago(6 * time.Minute)
	if s.hub.ReadNew(ctx); len(c.asked) != 1 {
		t.Fatal("it didn't rest with only a few waiting")
	}
	put(14)
	if err := s.hub.DB.Judge(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if s.hub.ReadNew(ctx); len(c.asked) != 2 {
		t.Fatal("it let a pile wait")
	}
	if s.hub.ReadNew(ctx); len(c.asked) != 2 {
		t.Fatal("it took no breath")
	}
}

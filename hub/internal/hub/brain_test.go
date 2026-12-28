package hub

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/fetch"
	"github.com/NandishwarSingh/nexus/hub/internal/graph"
	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

type brainAsker struct {
	ready bool
	says  []string
	asked []string
}

func (a *brainAsker) Ready(context.Context) bool { return a.ready }
func (a *brainAsker) Ask(ctx context.Context, how, about string) (string, error) {
	return a.Opinion(ctx, how, about)
}
func (a *brainAsker) Opinion(_ context.Context, _ string, about string) (string, error) {
	return a.next(about)
}
func (a *brainAsker) Think(ctx context.Context, how, about string) (string, error) {
	return a.Opinion(ctx, how, about)
}
func (a *brainAsker) next(about string) (string, error) {
	a.asked = append(a.asked, about)
	if len(a.says) == 0 {
		return "", errors.New("nothing to say")
	}
	said := a.says[0]
	a.says = a.says[1:]
	return said, nil
}

type brainTrip func(*http.Request) (*http.Response, error)

func (f brainTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func brainReply(r *http.Request, body string) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func openBrain(t *testing.T) *copySite {
	t.Helper()
	s := newCopySite(t)
	s.useLib()
	ctx := context.Background()
	s.h.Graph = &graph.Graph{DB: s.h.DB}
	if err := s.h.Graph.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	s.h.Fetch = &fetch.Fetcher{DB: s.h.DB, Log: s.h.Log}
	s.h.Pics = filepath.Join(s.dir, "pics")
	if err := os.MkdirAll(s.h.Pics, 0o700); err != nil {
		t.Fatal(err)
	}
	s.h.Backup = filepath.Join(s.dir, "backup")
	if err := os.MkdirAll(s.h.Backup, 0o700); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s *copySite) web() http.Handler {
	return s.h.Handler(Door{Owner: testOwner, Host: testHost}, testApp(), nil)
}

func (s *copySite) guestWeb() http.Handler {
	return s.h.Visitors().GuestHandler(testHost, testApp(), func() bool { return true })
}

func (s *copySite) readyItem(t *testing.T, id, title, topic, kind string) store.Item {
	t.Helper()
	ctx := context.Background()
	i := store.Item{ID: id, Topic: topic, Kind: kind, Title: title, By: "Maker " + id, Site: "example.org", URL: "https://example.org/" + id, Date: time.Now().Unix(), Len: 600, Views: 5000, Likes: 200}
	if _, err := s.h.DB.Put(ctx, i); err != nil {
		t.Fatal(err)
	}
	if _, err := s.h.DB.ExecContext(ctx, `UPDATE items SET img_state = 'ok', read_state = 'read' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	got, err := s.h.DB.Item(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func (s *copySite) pref(t *testing.T, k, v string) {
	t.Helper()
	s.say(t, `INSERT INTO prefs (k, v) VALUES (?, ?) ON CONFLICT (k) DO UPDATE SET v = excluded.v`, k, v)
}

func brainFeed(t *testing.T, h http.Handler, path string) []View {
	t.Helper()
	w := plReq(h, "GET", path, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("%s gave %d: %s", path, w.Code, w.Body)
	}
	var r struct{ Items []View }
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return r.Items
}

func brainPlace(l []View, id string) int {
	for k, v := range l {
		if v.ID == id {
			return k
		}
	}
	return -1
}

func brainPick(t *testing.T, s *copySite, id string) (fit float64, why string, aim int64, help string, ok bool) {
	t.Helper()
	err := s.h.Vault.With(func(db *sql.DB) error {
		err := db.QueryRow(`SELECT fit, why, aim, help FROM picks WHERE item = ?`, id).Scan(&fit, &why, &aim, &help)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		ok = err == nil
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return
}

func TestTheBrainSendsOnlyWhatTheOwnerDid(t *testing.T) {
	s := openBrain(t)
	ctx := context.Background()
	liked := s.readyItem(t, "liked1", "Liked boat log", "boats", "article")
	saved := s.readyItem(t, "saved1", "Saved boat guide", "boats", "article")
	skipped := s.readyItem(t, "skipped1", "Skipped boat advert", "boats", "article")
	own := s.readyItem(t, "lib-1", "Library treasure", "boats", "article")
	for id, what := range map[string]string{liked.ID: "up", saved.ID: "save", skipped.ID: "down", own.ID: "up"} {
		s.say(t, `INSERT INTO marks (item, what, at, topic, slot) VALUES (?, ?, unixepoch(), 'boats', 'like')`, id, what)
	}
	s.h.addNote(liked.ID, "you", "The deposit note words")
	if _, _, err := s.h.SaveBookmark(ctx, "https://bookmark.example/secret", "Bookmark secret title", "Reading", "Bookmark secret note"); err != nil {
		t.Fatal(err)
	}
	s.say(t, `INSERT INTO docs (id, kind, title, name, file, size, sha, added) VALUES ('chat1', 'chat', 'Chat secret title', 'chat.txt', 'chat.txt', 1, 'sha1', unixepoch())`)
	s.say(t, `INSERT INTO sections (doc, n, label, text) VALUES ('chat1', 0, '', 'Chat secret words')`)
	s.say(t, `INSERT INTO talk (who, text, at) VALUES ('you', 'Talk secret words', unixepoch())`)
	if _, err := s.h.DB.ExecContext(ctx, `INSERT INTO topics (id, name, slot, private) VALUES ('campus', 'Hidden College', 'like', 1)`); err != nil {
		t.Fatal(err)
	}
	c := &brainAsker{ready: true, says: []string{`{"portrait":"You like steady boats.","rules":["Pick boats"],"topics":{"boats":0.5},"searches":[]}`}}
	s.h.Asker = c
	if _, err := s.h.portray(ctx, 3, nil); err != nil {
		t.Fatal(err)
	}
	if len(c.asked) != 1 {
		t.Fatalf("asked %d questions", len(c.asked))
	}
	q := c.asked[0]
	for _, want := range []string{"Liked boat log", "Saved boat guide", "Skipped boat advert"} {
		if !strings.Contains(q, want) {
			t.Errorf("the question doesn't hold %q", want)
		}
	}
	for _, bad := range []string{"deposit note", "Bookmark secret", "Chat secret", "Talk secret", "Library treasure", "lib-1", "Hidden College"} {
		if strings.Contains(q, bad) {
			t.Errorf("the question holds %q", bad)
		}
	}
}

func TestGoalsOnlyGoWhenTheyAreOn(t *testing.T) {
	s := openBrain(t)
	ctx := context.Background()
	active, resting := "Stay afloat in rough seas", "Rest quietly on the dock"
	id, err := s.h.SetAim(ctx, 0, &active, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	rid, err := s.h.SetAim(ctx, 0, &resting, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	off := true
	if _, err := s.h.SetAim(ctx, rid, nil, &off, nil); err != nil {
		t.Fatal(err)
	}
	ask := func() string {
		t.Helper()
		aims, err := s.h.aimsOn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		c := &brainAsker{ready: true, says: []string{`{"portrait":"You like boats.","rules":[],"topics":{},"searches":[]}`}}
		s.h.Asker = c
		if _, err := s.h.portray(ctx, 0, aims); err != nil {
			t.Fatal(err)
		}
		if len(c.asked) != 1 {
			t.Fatalf("asked %d questions", len(c.asked))
		}
		return c.asked[0]
	}
	s.pref(t, "aims", "off")
	if q := ask(); strings.Contains(q, active) || strings.Contains(q, resting) || strings.Contains(q, `"goals"`) {
		t.Errorf("goals were sent while they were off: %s", q)
	}
	s.pref(t, "aims", "on")
	aims, err := s.h.aimsOn(ctx)
	if err != nil || len(aims) != 1 || aims[0].ID != id {
		t.Fatalf("goals on: %+v %v", aims, err)
	}
	q := ask()
	if !strings.Contains(q, active) || strings.Contains(q, resting) || !strings.Contains(q, `"goals"`) {
		t.Errorf("the wrong goals were sent: %s", q)
	}
	if _, err := s.h.SetAim(ctx, id, nil, &off, nil); err != nil {
		t.Fatal(err)
	}
	if q := ask(); strings.Contains(q, active) || strings.Contains(q, resting) || strings.Contains(q, `"goals"`) {
		t.Errorf("a resting goal was sent: %s", q)
	}
}

func TestNothingIsAskedWhileLockedOffOrOutOfTime(t *testing.T) {
	s := openBrain(t)
	ctx := context.Background()
	s.readyItem(t, "lockfeed", "A boat on the water", "boats", "article")
	was := wellKnown
	wellKnown = map[string]string{}
	t.Cleanup(func() { wellKnown = was })

	c := &brainAsker{ready: true, says: []string{`{}`}}
	s.h.Asker = c
	feed := func() {
		t.Helper()
		w := plReq(s.web(), "GET", "/api/feed?n=5", nil)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "A boat on the water") {
			t.Fatalf("the feed gave %d: %s", w.Code, w.Body)
		}
	}

	if err := s.h.Vault.SetPassword(ctx, "a long password"); err != nil {
		t.Fatal(err)
	}
	if err := s.h.Vault.Lock(); err != nil {
		t.Fatal(err)
	}
	if err := s.h.Think(ctx); err != nil {
		t.Fatal(err)
	}
	if len(c.asked) != 0 {
		t.Fatalf("asked while locked: %q", c.asked)
	}
	if s.h.brain.err != "" {
		t.Fatalf("locked and it says %q", s.h.brain.err)
	}
	feed()

	if err := s.h.Vault.Unlock(ctx, "a long password"); err != nil {
		t.Fatal(err)
	}
	s.pref(t, "brain", "off")
	if err := s.h.Think(ctx); err != nil {
		t.Fatal(err)
	}
	if len(c.asked) != 0 {
		t.Fatalf("asked with Claude off: %q", c.asked)
	}
	if s.h.brain.err != "" {
		t.Fatalf("Claude off and it says %q", s.h.brain.err)
	}
	feed()

	s.pref(t, "brain", "on")
	s.pref(t, "brain-used", time.Now().Format(time.DateOnly)+" "+fmt.Sprint(thinksADay))
	var out struct{}
	err := s.h.question(ctx, "how", map[string]string{"about": "boats"}, false, &out)
	if !errors.Is(err, errNoTime) {
		t.Fatalf("out of time: %v", err)
	}
	if len(c.asked) != 0 {
		t.Fatalf("asked after the day was used up: %q", c.asked)
	}
	if s.h.brain.err != "" {
		t.Fatalf("out of time and it says %q", s.h.brain.err)
	}
	feed()
}

func TestTheBrainReadsThePortraitAndSearches(t *testing.T) {
	s := openBrain(t)
	ctx := context.Background()
	goalWhat := "Keep the boats floating"
	gid, err := s.h.SetAim(ctx, 0, &goalWhat, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	said := fmt.Sprintf(`Before the JSON, as asked:
{"portrait":"  You like steady boats.  ","rules":["Pick boats","Check the maker"],"topics":{"boats":0.6,"nowhere":0.2},"searches":[
{"place":"youtube","q":"boat repair diaries","topic":"boats","why":"next to boats","goal":%d},
{"place":"github","q":"hull plans","topic":"nowhere","why":"one step away","goal":0},
{"place":"songs","q":"sea shanties","topic":"boats","why":"songs are elsewhere"},
{"place":"pictures","q":"boat photos","topic":"boats","why":"pictures are elsewhere"},
{"place":"bing","q":"a search nowhere","topic":"boats","why":"no such place"},
{"place":"wikipedia","q":"   ","topic":"boats","why":"no words"}]}
That was the JSON.`, gid)
	c := &brainAsker{ready: true, says: []string{said}}
	s.h.Asker = c
	p, err := s.h.portray(ctx, 2, []goalLine{{ID: gid, Goal: goalWhat}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Text != "You like steady boats." || len(p.Rules) != 2 {
		t.Fatalf("portrait: %+v", p)
	}
	if _, ok := p.Topics["nowhere"]; ok {
		t.Fatalf("kept a topic that doesn't exist: %+v", p.Topics)
	}
	var text, topics string
	if err := s.h.Vault.With(func(db *sql.DB) error {
		return db.QueryRow(`SELECT text, topics FROM portraits ORDER BY id DESC LIMIT 1`).Scan(&text, &topics)
	}); err != nil {
		t.Fatal(err)
	}
	if text != p.Text || strings.Contains(topics, "nowhere") {
		t.Fatalf("stored portrait %q topics %s", text, topics)
	}
	var places, qs []string
	err = s.h.Vault.With(func(db *sql.DB) error {
		rows, err := db.Query(`SELECT place, q, topic, aim FROM hunts ORDER BY id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var place, q, topic string
			var aim int64
			if err := rows.Scan(&place, &q, &topic, &aim); err != nil {
				return err
			}
			places, qs = append(places, place), append(qs, q)
			if place == "youtube" && (q != "boat repair diaries" || topic != "boats" || aim != gid) {
				t.Errorf("youtube search was %q topic %q aim %d", q, topic, aim)
			}
			if place == "github" && (q != "hull plans" || topic != "" || aim != 0) {
				t.Errorf("github search was %q topic %q aim %d", q, topic, aim)
			}
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(places) != 2 {
		t.Fatalf("stored searches %v", qs)
	}
	for _, bad := range []string{"songs", "pictures", "bing", "wikipedia"} {
		if slices := strings.Join(places, " "); strings.Contains(slices, bad) {
			t.Errorf("kept a search at %s: %v", bad, places)
		}
	}
}

func TestASearchWithAnUnknownGoalIsNotKept(t *testing.T) {
	s := openBrain(t)
	ctx := context.Background()
	s.h.Asker = &brainAsker{ready: true, says: []string{`{"portrait":"You like boats.","rules":[],"topics":{},"searches":[{"place":"youtube","q":"a boat search","topic":"boats","why":"next to boats","goal":4242}]}`}}
	if _, err := s.h.portray(ctx, 0, nil); err != nil {
		t.Fatal(err)
	}
	var aim int64
	err := s.h.Vault.With(func(db *sql.DB) error {
		err := db.QueryRow(`SELECT aim FROM hunts WHERE q = 'a boat search'`).Scan(&aim)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if aim != 0 {
		t.Errorf("a search stored aim %d, a goal that doesn't exist", aim)
	}
}

func TestBadPortraitAnswersStoreNothing(t *testing.T) {
	s := openBrain(t)
	ctx := context.Background()
	s.h.Asker = &brainAsker{ready: true, says: []string{`{"portrait":"You like boats.","rules":["Pick boats"],"topics":{},"searches":[]}`}}
	if _, err := s.h.portray(ctx, 1, nil); err != nil {
		t.Fatal(err)
	}
	before := 0
	if err := s.h.Vault.With(func(db *sql.DB) error { return db.QueryRow(`SELECT count(*) FROM portraits`).Scan(&before) }); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		said string
	}{
		{"a list instead of an object", `[{"portrait":"A list cannot be a portrait"}]`},
		{"broken JSON", `Here it is: {"portrait": "oops", }`},
		{"no JSON at all", `There is no object in this answer.`},
		{"an empty portrait", `{"portrait":"   ","rules":[],"topics":{},"searches":[]}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			s.h.Asker = &brainAsker{ready: true, says: []string{c.said}}
			if _, err := s.h.portray(ctx, 1, nil); err == nil {
				t.Fatal("it took the answer")
			}
			var n int
			var text string
			if err := s.h.Vault.With(func(db *sql.DB) error {
				if err := db.QueryRow(`SELECT count(*) FROM portraits`).Scan(&n); err != nil {
					return err
				}
				return db.QueryRow(`SELECT text FROM portraits ORDER BY id DESC LIMIT 1`).Scan(&text)
			}); err != nil {
				t.Fatal(err)
			}
			if n != before || text != "You like boats." {
				t.Fatalf("portraits %d, latest %q", n, text)
			}
		})
	}
}

func TestMarksStayInRangeAndOnlyForWhatWasAsked(t *testing.T) {
	s := openBrain(t)
	ctx := context.Background()
	for _, id := range []string{"ask1", "ask2", "ask3"} {
		s.readyItem(t, id, "A boat called "+id, "boats", "article")
	}
	what := "Learn the ropes"
	gid, err := s.h.SetAim(ctx, 0, &what, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &brainAsker{ready: true, says: []string{"Here are the marks:\n" + fmt.Sprintf(`[{"id":"ask1","fit":-4,"why":"Too low","goal":0,"help":""},{"id":"ask2","fit":14,"why":"Too high","goal":999,"help":"made up"},{"id":"ask3","fit":5,"why":"middle","goal":%d,"help":"learns the ropes"},{"id":"ghost","fit":10,"why":"not asked","goal":0,"help":""}]`, gid) + "\nThat was all."}}
	s.h.Asker = c
	if err := s.h.markAll(ctx, portrait{Text: "You like boats.", Rules: []string{"Pick boats"}}, []goalLine{{ID: gid, Goal: what}}); err != nil {
		t.Fatal(err)
	}
	if len(c.asked) != 1 {
		t.Fatalf("asked %d questions", len(c.asked))
	}
	if fit, why, aim, _, ok := brainPick(t, s, "ask1"); !ok || fit != 0 || why != "Too low" || aim != 0 {
		t.Errorf("ask1 was %v %q %d %v", fit, why, aim, ok)
	}
	if fit, why, aim, help, ok := brainPick(t, s, "ask2"); !ok || fit != 10 || why != "Too high" || aim != 0 || help != "" {
		t.Errorf("ask2 was %v %q %d %q %v", fit, why, aim, help, ok)
	}
	if fit, why, aim, help, ok := brainPick(t, s, "ask3"); !ok || fit != 5 || why != "middle" || aim != gid || help != "learns the ropes" {
		t.Errorf("ask3 was %v %q %d %q %v", fit, why, aim, help, ok)
	}
	if _, _, _, _, ok := brainPick(t, s, "ghost"); ok {
		t.Error("a mark for something that wasn't asked about was stored")
	}
}

func TestOldMarksSurviveAFailedQuestion(t *testing.T) {
	s := openBrain(t)
	ctx := context.Background()
	s.readyItem(t, "oldone", "An old boat story", "boats", "article")
	old := time.Now().Add(-40 * 24 * time.Hour).Unix()
	s.say(t, `INSERT INTO picks (item, fit, why, aim, help, at) VALUES ('oldone', 9, 'Still good', 0, '', ?)`, old)
	s.h.Asker = &brainAsker{ready: true, says: []string{`Here: {"portrait": }`}}
	if err := s.h.markAll(ctx, portrait{Text: "You like boats."}, nil); err == nil {
		t.Fatal("it took a broken answer")
	}
	if fit, why, _, _, ok := brainPick(t, s, "oldone"); !ok || fit != 9 || why != "Still good" {
		t.Fatalf("the old mark is %v %q %v", fit, why, ok)
	}
	var n int
	if err := s.h.Vault.With(func(db *sql.DB) error { return db.QueryRow(`SELECT count(*) FROM picks`).Scan(&n) }); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("there are %d marks after the failed question", n)
	}
}

func TestMoreThanTwelveThingsAreNotBroughtIn(t *testing.T) {
	s := openBrain(t)
	ctx := context.Background()
	now := time.Now().Unix()
	urls := map[string]string{}
	for _, q := range []string{"alpha", "beta"} {
		s.say(t, `INSERT INTO hunts (at, place, q, topic, why, aim, done) VALUES (?, 'hackernews', ?, 'boats', 'why', 0, 0)`, now, q)
		for k := range 9 {
			urls[fmt.Sprintf("%s-%d", q, k)] = fmt.Sprintf("https://find.example/%s-%d", q, k)
		}
	}
	old := safehttp.Client
	t.Cleanup(func() { safehttp.Client = old })
	safehttp.Client = &http.Client{Transport: brainTrip(func(r *http.Request) (*http.Response, error) {
		var hits []map[string]any
		q := r.URL.Query().Get("query")
		for k := range 9 {
			hits = append(hits, map[string]any{"objectID": fmt.Sprintf("%s-%d", q, k), "title": "Found " + q + " " + fmt.Sprint(k), "url": fmt.Sprintf("https://find.example/%s-%d", q, k), "points": 100, "num_comments": 4, "created_at_i": now})
		}
		b, _ := json.Marshal(map[string]any{"hits": hits})
		return brainReply(r, string(b))
	})}

	var marks []map[string]any
	var all []string
	for _, q := range []string{"alpha", "beta"} {
		for k := range 9 {
			key := fmt.Sprintf("%s-%d", q, k)
			id := store.ID(store.Canonical(urls[key]))
			all = append(all, id)
		}
	}
	for k, id := range all {
		fit := 9
		topic := "boats"
		if k == 11 {
			fit = 12
		}
		if k == 12 {
			fit = 5
		}
		if k == 11 {
			topic = "nowhere"
		}
		marks = append(marks, map[string]any{"id": id, "topic": topic, "fit": fit, "why": "Worth a look", "goal": 999, "help": "made up"})
	}
	marks = append(marks, map[string]any{"id": "was-not-found", "topic": "boats", "fit": 10, "why": "Not asked", "goal": 0, "help": ""})
	said, _ := json.Marshal(marks)
	s.h.Asker = &brainAsker{ready: true, says: []string{"Marks follow:\n" + string(said) + "\nDone."}}
	if err := s.h.hunt(ctx, portrait{Text: "You like boats."}, nil); err != nil {
		t.Fatal(err)
	}
	var n, picked, mine int
	if err := s.h.Vault.With(func(db *sql.DB) error {
		return db.QueryRow(`SELECT count(*), coalesce(sum(aim = 0 AND help = ''), 0) FROM picks`).Scan(&picked, &n)
	}); err != nil {
		t.Fatal(err)
	}
	if picked != 12 || n != 12 {
		t.Fatalf("%d marks, %d of them clean", picked, n)
	}
	if err := s.h.DB.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(mine = 1), 0) FROM items WHERE why = 'Nexus went looking for this.'`).Scan(&n, &mine); err != nil {
		t.Fatal(err)
	}
	if n != 12 || mine != 12 {
		t.Fatalf("%d came in, %d are the owner's", n, mine)
	}
	if fit, _, _, _, ok := brainPick(t, s, all[11]); !ok || fit != 10 {
		t.Errorf("the mark above ten was %v %v", fit, ok)
	}
	if _, _, _, _, ok := brainPick(t, s, all[12]); ok {
		t.Error("a mark below six was stored")
	}
	var topic string
	if err := s.h.DB.QueryRowContext(ctx, `SELECT topic FROM items WHERE id = ?`, all[11]).Scan(&topic); err != nil {
		t.Fatal(err)
	}
	if topic != "boats" {
		t.Errorf("a thing from a topic that doesn't exist went in as %q", topic)
	}
	var pending int
	if err := s.h.Vault.With(func(db *sql.DB) error { return db.QueryRow(`SELECT count(*) FROM hunts WHERE done = 0`).Scan(&pending) }); err != nil {
		t.Fatal(err)
	}
	if pending != 0 {
		t.Errorf("%d searches are still waiting", pending)
	}
}

func TestMarksAndAimsChangeTheFeed(t *testing.T) {
	s := openBrain(t)
	h := s.web()
	var ids []string
	for k := range 12 {
		id := fmt.Sprintf("feed%02d", k)
		s.readyItem(t, id, fmt.Sprintf("Boat card %d", k), "boats", "article")
		ids = append(ids, id)
	}
	high, low := ids[0], ids[1]
	if _, err := s.h.DB.ExecContext(context.Background(), `UPDATE items SET date = date - 3*86400 WHERE id = ?`, high); err != nil {
		t.Fatal(err)
	}
	s.say(t, `INSERT INTO picks (item, fit, why, aim, help, at) VALUES (?, 10, 'They would tell a friend', 0, '', unixepoch())`, high)
	s.say(t, `INSERT INTO picks (item, fit, why, aim, help, at) VALUES (?, 1, '', 0, '', unixepoch())`, low)
	earlier, sumHigh, sumLow := 0, 0, 0
	for range 6 {
		l := brainFeed(t, h, "/api/feed?n=50")
		hi, lo := brainPlace(l, high), brainPlace(l, low)
		if hi < 0 || lo < 0 {
			t.Fatalf("the feed gave %d and %d: %v", hi, lo, l)
		}
		if hi < lo {
			earlier++
		}
		sumHigh, sumLow = sumHigh+hi, sumLow+lo
	}
	if earlier < 5 || sumLow-sumHigh < 12 {
		t.Errorf("the high mark stood before the low one %d times out of 6, at %d and %d on average", earlier, sumHigh/6, sumLow/6)
	}
	var note string
	w := plReq(h, "GET", "/api/feed?n=50", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("feed: %d %s", w.Code, w.Body)
	}
	var r struct{ Items []View }
	if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	for _, v := range r.Items {
		if v.ID == high {
			note = v.Note
		}
		if v.ID == low && v.Note != "" {
			t.Errorf("the low mark got the note %q", v.Note)
		}
	}
	if note != "They would tell a friend" {
		t.Errorf("the card for the high mark has note %q", note)
	}
}

func TestAimsTakeTheirShareOfTheFeed(t *testing.T) {
	s := openBrain(t)
	ctx := context.Background()
	h := s.web()
	if _, err := s.h.DB.ExecContext(ctx, `INSERT INTO topics (id, name, slot) VALUES ('sails', 'Sails', 'surprise'), ('knots', 'Knots', 'new')`); err != nil {
		t.Fatal(err)
	}
	w := plReq(h, "POST", "/api/aims", map[string]string{"What": "Stay afloat"})
	if w.Code != http.StatusOK {
		t.Fatalf("new goal: %d %s", w.Code, w.Body)
	}
	var goal struct{ ID int64 }
	if err := json.Unmarshal(w.Body.Bytes(), &goal); err != nil || goal.ID == 0 {
		t.Fatalf("goal: %s %v", w.Body, err)
	}
	if w := plReq(h, "PUT", "/api/brain", map[string]any{"Goals": true, "Share": "little"}); w.Code != http.StatusOK {
		t.Fatalf("goals on: %d %s", w.Code, w.Body)
	}
	if w := plReq(h, "PUT", "/api/brain", map[string]any{"Share": "a lot"}); w.Code != http.StatusBadRequest {
		t.Errorf("a share that isn't one of the three gave %d", w.Code)
	}
	for _, slot := range []struct {
		topic, prefix string
		steps         int
	}{{"boats", "like", 20}, {"sails", "surprise", 20}, {"knots", "new", 20}} {
		for k := range slot.steps {
			for _, aim := range []bool{false, true} {
				id := fmt.Sprintf("%s-%d-%v", slot.prefix, k, aim)
				s.readyItem(t, id, "Boat card "+strings.ReplaceAll(id, "-", ""), slot.topic, "article")
				fit := 10
				if aim {
					fit = 5
				}
				s.say(t, `INSERT INTO picks (item, fit, why, aim, help, at) VALUES (?, ?, '', ?, ?, unixepoch())`, id, fit, map[bool]int64{true: goal.ID, false: 0}[aim], map[bool]string{true: "Shows the way", false: ""}[aim])
			}
		}
	}
	for _, c := range []struct {
		share string
		want  int
	}{{"little", 3}, {"half", 5}, {"most", 8}} {
		if w := plReq(h, "PUT", "/api/brain", map[string]any{"Share": c.share}); w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", c.share, w.Code, w.Body)
		}
		items := brainFeed(t, h, "/api/feed?n=10")
		if len(items) != 10 {
			t.Fatalf("%s gave %d cards: %v", c.share, len(items), items)
		}
		n := 0
		for _, v := range items {
			if v.Aim != nil {
				n++
				if v.Aim.ID != goal.ID || v.Aim.What != "Stay afloat" {
					t.Errorf("wrong aim on %s: %+v", v.ID, v.Aim)
				}
			}
		}
		if n < c.want-1 || n > c.want+1 {
			t.Errorf("share %s gave %d of ten aims, want about %d", c.share, n, c.want)
		}
	}
	if w := plReq(h, "PUT", "/api/brain", map[string]any{"Goals": false}); w.Code != http.StatusOK {
		t.Fatalf("goals off: %d %s", w.Code, w.Body)
	}
	for _, v := range brainFeed(t, h, "/api/feed?n=10") {
		if v.Aim != nil {
			t.Errorf("goal mode is off and %s has an aim", v.ID)
		}
	}
}

func TestGoalsHaveLimitsRestAndComeBack(t *testing.T) {
	s := openBrain(t)
	h := s.web()
	aim := func(what string) int64 {
		t.Helper()
		w := plReq(h, "POST", "/api/aims", map[string]string{"What": what})
		if w.Code != http.StatusOK {
			t.Fatalf("%q gave %d: %s", what, w.Code, w.Body)
		}
		var r struct{ ID int64 }
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil || r.ID == 0 {
			t.Fatalf("new goal: %s %v", w.Body, err)
		}
		return r.ID
	}
	for _, bad := range []string{"ab", strings.Repeat("a", 301)} {
		if w := plReq(h, "POST", "/api/aims", map[string]string{"What": bad}); w.Code != http.StatusBadRequest {
			t.Errorf("%d letters gave %d", len([]rune(bad)), w.Code)
		}
	}
	first := aim("abc")
	aim(strings.Repeat("b", 300))
	for k := range 6 {
		aim(fmt.Sprintf("Goal number %d", k))
	}
	if w := plReq(h, "POST", "/api/aims", map[string]string{"What": "One more goal"}); w.Code != http.StatusBadRequest {
		t.Errorf("a ninth goal gave %d: %s", w.Code, w.Body)
	}
	aims := func() []Aim {
		t.Helper()
		w := plReq(h, "GET", "/api/brain", nil)
		if w.Code != http.StatusOK {
			t.Fatalf("brain: %d %s", w.Code, w.Body)
		}
		var r struct{ Aims []Aim }
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		return r.Aims
	}
	if l := aims(); len(l) != 8 {
		t.Fatalf("%d goals", len(l))
	}
	path := fmt.Sprintf("/api/aims/%d", first)
	if w := plReq(h, "PATCH", path, map[string]any{"What": "ab"}); w.Code != http.StatusBadRequest {
		t.Errorf("short edit gave %d", w.Code)
	}
	if w := plReq(h, "PATCH", fmt.Sprintf("/api/aims/%d", 9999), map[string]any{"Off": true}); w.Code != http.StatusBadRequest {
		t.Errorf("a goal that isn't there gave %d", w.Code)
	}
	if w := plReq(h, "PATCH", path, map[string]any{"Off": true}); w.Code != http.StatusOK {
		t.Fatalf("rest: %d %s", w.Code, w.Body)
	}
	find := func(l []Aim, id int64) *Aim {
		for k := range l {
			if l[k].ID == id {
				return &l[k]
			}
		}
		return nil
	}
	if a := find(aims(), first); a == nil || !a.Off {
		t.Fatalf("the goal isn't resting: %+v", a)
	}
	if w := plReq(h, "PATCH", path, map[string]any{"Off": false}); w.Code != http.StatusOK {
		t.Fatalf("back from rest: %d %s", w.Code, w.Body)
	}
	if a := find(aims(), first); a == nil || a.Off {
		t.Fatalf("the goal is still resting: %+v", a)
	}
	if w := plReq(h, "PATCH", path, map[string]any{"Gone": true}); w.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", w.Code, w.Body)
	}
	if a := find(aims(), first); a != nil {
		t.Fatalf("a removed goal is still there: %+v", a)
	}
	if w := plReq(h, "PATCH", path, map[string]any{"Gone": false}); w.Code != http.StatusOK {
		t.Fatalf("bring back: %d %s", w.Code, w.Body)
	}
	if a := find(aims(), first); a == nil {
		t.Fatal("the goal didn't come back")
	}
}

func TestANewGoalMarksEverythingAgain(t *testing.T) {
	s := openBrain(t)
	ctx := context.Background()
	s.readyItem(t, "again1", "A boat to mark again", "boats", "article")
	s.say(t, `INSERT INTO picks (item, fit, why, aim, help, at) VALUES ('again1', 9, 'Old high mark', 0, '', unixepoch())`)
	s.say(t, `INSERT INTO hunts (at, place, q, topic, why, aim, done) VALUES (unixepoch(), 'youtube', 'waiting search', 'boats', 'why', 0, 0)`)
	s.say(t, `INSERT INTO hunts (at, place, q, topic, why, aim, done) VALUES (unixepoch(), 'youtube', 'done search', 'boats', 'why', 0, 1)`)
	if fit, why, _, _, ok := brainPick(t, s, "again1"); !ok || fit != 9 || why != "Old high mark" {
		t.Fatalf("the old mark is %v %q %v", fit, why, ok)
	}
	what := "Learn something new"
	if _, err := s.h.SetAim(ctx, 0, &what, nil, nil); err != nil {
		t.Fatal(err)
	}
	if fit, why, _, _, ok := brainPick(t, s, "again1"); !ok || fit != 9 || why != "Old high mark" {
		t.Fatalf("the old mark stopped counting too soon: %v %q %v", fit, why, ok)
	}
	var at int64
	var waiting, finished int
	if err := s.h.Vault.With(func(db *sql.DB) error {
		if err := db.QueryRow(`SELECT at FROM picks WHERE item = 'again1'`).Scan(&at); err != nil {
			return err
		}
		if err := db.QueryRow(`SELECT count(*) FROM hunts WHERE done = 0`).Scan(&waiting); err != nil {
			return err
		}
		return db.QueryRow(`SELECT count(*) FROM hunts WHERE done = 1`).Scan(&finished)
	}); err != nil {
		t.Fatal(err)
	}
	if at != 0 || waiting != 0 || finished != 1 || s.h.Pref("brain-again") != "1" {
		t.Fatalf("after a new goal: at %d waiting %d finished %d again %q", at, waiting, finished, s.h.Pref("brain-again"))
	}
	c := &brainAsker{ready: true, says: []string{`[{"id":"again1","fit":3,"why":"Fresh look","goal":0,"help":""}]`}}
	s.h.Asker = c
	if err := s.h.markAll(ctx, portrait{Text: "You like boats."}, nil); err != nil {
		t.Fatal(err)
	}
	if len(c.asked) != 1 || !strings.Contains(c.asked[0], "again1") {
		t.Fatalf("the new goal didn't ask again: %q", c.asked)
	}
	if fit, why, _, _, ok := brainPick(t, s, "again1"); !ok || fit != 3 || why != "Fresh look" {
		t.Fatalf("the new mark is %v %q %v", fit, why, ok)
	}
}

func TestVisitorsGetNothingTheBrainDid(t *testing.T) {
	s := openBrain(t)
	ctx := context.Background()
	if _, err := s.h.DB.ExecContext(ctx, `INSERT INTO topics (id, name, slot) VALUES ('music', 'Music', 'like')`); err != nil {
		t.Fatal(err)
	}
	public := s.readyItem(t, "open1", "An open boat story", "boats", "article")
	if err := s.h.addNote(public.ID, "you", "A note for the owner"); err != nil {
		t.Fatal(err)
	}
	s.say(t, `INSERT INTO marks (item, what, at, topic, slot) VALUES ('open1', 'up', unixepoch(), 'boats', 'like')`)
	what := "Stay afloat"
	gid, err := s.h.SetAim(ctx, 0, &what, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.pref(t, "aims", "on")
	s.say(t, `INSERT INTO picks (item, fit, why, aim, help, at) VALUES ('open1', 9, 'A reason for the owner', ?, 'This helps you', unixepoch())`, gid)
	s.say(t, `INSERT INTO portraits (at, votes, text, rules, topics) VALUES (unixepoch(), 1, 'Secret portrait words', '[]', '{}')`)

	picture := store.Item{ID: "brought-pic", Topic: "boats", Kind: "picture", Title: "Brought secret picture", By: "Maker", Site: "example.org", URL: "https://example.org/brought-pic", Date: time.Now().Unix()}
	if err := s.h.bring(ctx, picture, "Nexus went looking for this.", false); err != nil {
		t.Fatal(err)
	}
	song := store.Item{ID: "brought-song", Topic: "music", Kind: "song", Title: "Brought secret song", By: "Singer", Site: "YouTube", URL: "https://youtube.com/watch?v=brought", YT: "brought", Date: time.Now().Unix(), Len: 200}
	if err := s.h.bring(ctx, song, "Nexus went looking for this.", false); err != nil {
		t.Fatal(err)
	}
	for k := range 10 {
		id := fmt.Sprintf("tune%d", k)
		s.readyItem(t, id, fmt.Sprintf("A public tune %d", k), "music", "song")
	}
	if _, err := s.h.DB.ExecContext(ctx, `UPDATE items SET img_state = 'ok', read_state = 'read' WHERE id IN ('brought-pic', 'brought-song')`); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.h.Pics, "brought-pic.jpg"), []byte("picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	var mine, kept int
	if err := s.h.DB.QueryRowContext(ctx, `SELECT mine, kept FROM items WHERE id = 'brought-pic'`).Scan(&mine, &kept); err != nil {
		t.Fatal(err)
	}
	if mine != 1 || kept != 0 {
		t.Fatalf("a thing the brain brought in has mine %d kept %d", mine, kept)
	}
	guest := s.guestWeb()
	for _, p := range []string{"/api/boot", "/api/feed?n=50", "/api/items?n=60", "/api/search?q=brought", "/api/reel?n=30", "/api/mixes", "/api/items/open1"} {
		w := plVisitorReq(guest, "GET", p, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s gave %d: %s", p, w.Code, w.Body)
		}
		body := w.Body.String()
		for _, bad := range []string{"Brought secret", "A note for the owner", "A reason for the owner", "This helps you", "Secret portrait words", "You like", "aim"} {
			if strings.Contains(body, bad) {
				t.Errorf("%s showed a visitor %q", p, bad)
			}
		}
	}
	for _, p := range []string{"/api/items/brought-pic", "/api/items/brought-song", "/img/brought-pic.jpg"} {
		if w := plVisitorReq(guest, "GET", p, nil); w.Code != http.StatusNotFound {
			t.Errorf("a visitor got %d from %s: %s", w.Code, p, w.Body)
		}
	}
	for _, p := range []string{"/api/brain", "/api/aims", "/api/find"} {
		if w := plVisitorReq(guest, "GET", p, nil); w.Code != http.StatusNotFound {
			t.Errorf("a visitor got %d from %s: %s", w.Code, p, w.Body)
		}
	}
}

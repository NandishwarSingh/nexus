package graph

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// site is a Wikidata of our own. Every film is directed by Q900 and named by one work of its own.
type site struct {
	mu     sync.Mutex
	asked  []string // what kind of request came, in order
	at     []time.Time
	answer func(n int, w http.ResponseWriter) bool // may refuse the request that came as number n
	bad    string                                  // a question about this one is an error
	pages  []page                                  // what a search can find, best known first; one film of any name when empty
	called map[string]page                         // what these ids are, when it matters
}

// page is something with a name on Wikidata: what it is, and in how many languages it's written about.
type page struct {
	id, label, class string
	languages        int
}

var wdID = regexp.MustCompile(`wd:(Q\d+)`)

func (s *site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	what := r.Form.Get("action")
	if q := r.Form.Get("query"); strings.Contains(q, "AS ?q") {
		what = "named by"
	} else if strings.Contains(q, "sitelinks") {
		what = "which"
	} else if q != "" {
		what = "names"
	}
	s.mu.Lock()
	s.asked, s.at = append(s.asked, what), append(s.at, time.Now())
	n := len(s.asked)
	s.mu.Unlock()
	if s.answer != nil && s.answer(n, w) {
		return
	}
	value := func(v string) map[string]string { return map[string]string{"value": v} }
	const e = "http://www.wikidata.org/entity/"
	rows := []map[string]any{}
	switch what {
	case "wbsearchentities":
		hits := []map[string]string{}
		for _, p := range s.pages {
			if strings.EqualFold(p.label, r.Form.Get("search")) {
				hits = append(hits, map[string]string{"id": p.id, "label": p.label})
			}
		}
		if s.pages == nil {
			hits = append(hits, map[string]string{"id": "Q7", "label": r.Form.Get("search"), "description": "film"})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"search": hits})
		return
	case "which":
		q := r.Form.Get("query")
		_, classes, stated := strings.Cut(q, "VALUES ?c {")
		for _, p := range append(s.pages, page{"Q7", "", "Q11424", 20}) {
			if strings.Contains(q, "wd:"+p.id+" ") && (!stated || strings.Contains(classes, "wd:"+p.class+" ")) {
				rows = append(rows, map[string]any{"i": value(e + p.id), "s": value(fmt.Sprint(p.languages))})
			}
		}
	case "wbgetentities":
		out := map[string]any{}
		for _, id := range strings.Split(r.Form.Get("ids"), "|") {
			if id == s.bad {
				fmt.Fprint(w, `{"error":{"code":"no-such-entity","info":"Could not find an entity"}}`)
				return
			}
			claim := func(id string) any {
				return map[string]any{"rank": "normal", "mainsnak": map[string]any{"datavalue": map[string]any{"value": map[string]string{"id": id}}}}
			}
			out[id] = map[string]any{"descriptions": map[string]any{"en": value("film " + id)}, "claims": map[string]any{"P57": []any{claim("Q900")}}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"entities": out})
		return
	case "named by":
		for _, m := range regexp.MustCompile(`\(wd:(Q\d+) AS \?q\)`).FindAllStringSubmatch(r.Form.Get("query"), -1) {
			rows = append(rows, map[string]any{"i": value(e + m[1] + "00"), "p": value("http://www.wikidata.org/prop/direct/P144"), "q": value(e + m[1])})
		}
	case "names":
		for _, m := range wdID.FindAllStringSubmatch(r.Form.Get("query"), -1) {
			p, ok := s.called[m[1]]
			if !ok {
				p = page{label: "Name of " + m[1], class: "Q5"}
			}
			rows = append(rows, map[string]any{"i": value(e + m[1]), "l": value(p.label), "d": value("about it"), "t": value(e + p.class)})
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"results": map[string]any{"bindings": rows}})
}

func wikidata(t *testing.T, s *site) {
	t.Helper()
	srv := httptest.NewServer(s)
	was := []any{safehttp.Client, api, sparql, rest, breath}
	safehttp.Client, api, sparql, rest, breath = srv.Client(), srv.URL+"/api", srv.URL+"/sparql", time.Millisecond, time.Millisecond
	turn.at = time.Time{}
	t.Cleanup(func() {
		srv.Close()
		safehttp.Client, api, sparql, rest, breath = was[0].(*http.Client), was[1].(string), was[2].(string), was[3].(time.Duration), was[4].(time.Duration)
		turn.at = time.Time{}
	})
}

func films(n int) (l [][3]string) {
	for k := range n {
		l = append(l, [3]string{fmt.Sprintf("Q%d", 10+k), fmt.Sprintf("Film %d", k), "film"})
	}
	return l
}

func waiting(t *testing.T, g *Graph) (n int) {
	t.Helper()
	if err := g.DB.QueryRow(`SELECT count(*) FROM nodes WHERE looked = 0 AND label LIKE 'Film %'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestTenThingsTakeThreeRequests(t *testing.T) {
	s := &site{}
	wikidata(t, s)
	g := build(t, films(20), nil)
	added, err := g.Grow(t.Context(), 20, quiet)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"wbgetentities", "named by", "names", "wbgetentities", "named by", "names"}; !slices.Equal(s.asked, want) {
		t.Errorf("asked %q", s.asked)
	}
	// Each film has its director and the work made from it.
	if added != 40 || waiting(t, g) != 0 {
		t.Errorf("%d links, %d films left", added, waiting(t, g))
	}
	var how, kind, about string
	if err := g.DB.QueryRow(`SELECT l.how, n.kind, (SELECT about FROM nodes WHERE id = 'Q10') FROM links l JOIN nodes n ON n.id = l.b WHERE l.a = 'Q10' AND l.b = 'Q900'`).Scan(&how, &kind, &about); err != nil || how != "directed by" || kind != "Person" || about != "film Q10" {
		t.Errorf("%q %q %q %v", how, kind, about, err)
	}
	if err := g.DB.QueryRow(`SELECT how FROM links WHERE a = 'Q1000' AND b = 'Q10'`).Scan(&how); err != nil || how != "based on" {
		t.Errorf("the work that names it: %q %v", how, err)
	}
}

func TestARefusalIsWaitedOut(t *testing.T) {
	// The third and fourth request come too soon.
	s := &site{answer: func(n int, w http.ResponseWriter) bool {
		if n == 3 || n == 4 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
		}
		return n == 3 || n == 4
	}}
	wikidata(t, s)
	g := build(t, films(10), nil)
	if added, err := g.Grow(t.Context(), 10, quiet); err != nil || added != 20 || waiting(t, g) != 0 {
		t.Fatalf("%d links, %v", added, err)
	}
	if len(s.at) != 5 {
		t.Fatalf("%d requests, want 5", len(s.at))
	}
	for _, k := range []int{3, 4} {
		if gap := s.at[k].Sub(s.at[k-1]); gap < time.Second {
			t.Errorf("asked again after %v, the site said one second", gap)
		}
	}
}

func TestABusySiteStopsTheNightAndKeepsWhatItGot(t *testing.T) {
	s := &site{answer: func(n int, w http.ResponseWriter) bool {
		if n > 3 {
			w.WriteHeader(http.StatusTooManyRequests)
		}
		return n > 3
	}}
	wikidata(t, s)
	g := build(t, films(40), nil)
	added, err := g.Grow(t.Context(), 40, quiet)
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("gave %v", err)
	}
	if added != 20 || waiting(t, g) != 30 {
		t.Errorf("%d links, %d films left", added, waiting(t, g))
	}
	if len(s.asked) != 3+refusals {
		t.Errorf("%d requests at a site that said no", len(s.asked))
	}
	s.answer = nil
	// More than the films, because what the first ten brought waits as well.
	if _, err := g.Grow(t.Context(), 100, quiet); err != nil || waiting(t, g) != 0 {
		t.Errorf("the next night: %v, %d films left", err, waiting(t, g))
	}
}

func TestOneBadNameDoesntCostTheOthers(t *testing.T) {
	s := &site{bad: "Q13"}
	wikidata(t, s)
	g := build(t, films(10), nil)
	if _, err := g.Grow(t.Context(), 10, quiet); err != nil {
		t.Fatal(err)
	}
	if n := waiting(t, g); n != 1 {
		t.Errorf("%d films left, want only the bad one", n)
	}
}

func TestLookFindsAThingByItsName(t *testing.T) {
	s := &site{}
	wikidata(t, s)
	g := build(t, [][3]string{{"boats", "Boats", "film"}}, nil)
	if n, err := g.Look(t.Context(), "boats"); err != nil || n != 2 {
		t.Fatalf("%d links, %v", n, err)
	}
}

// matched gives the Wikidata page and the description a thing ended up with.
func matched(t *testing.T, g *Graph, id string) (page, about string) {
	t.Helper()
	if err := g.DB.QueryRow(`SELECT wd, about FROM nodes WHERE id = ?`, id).Scan(&page, &about); err != nil {
		t.Fatal(err)
	}
	return
}

func TestOnlyTheRightKindOfThingIsMatched(t *testing.T) {
	const person, film, song, village, agency, plant = "Q5", "Q11424", "Q2188189", "Q532", "Q43229", "Q16521"
	for _, c := range []struct {
		name, kind string
		pages      []page
		want       string
	}{
		{"the right one comes second", "Agency", []page{{"Q31", "Heron", plant, 20}, {"Q32", "Heron", agency, 180}}, "Q32"},
		{"only something else has the name", "Song", []page{{"Q31", "Heron", village, 5}}, ""},
		{"a kind that can't be checked", "Listening device", []page{{"Q31", "Heron", film, 56}}, ""},
		{"two people of one name", "Person", []page{{"Q31", "Heron", person, 9}, {"Q32", "Heron", person, 2}}, ""},
		{"a person of that name, and a film", "Person", []page{{"Q31", "Heron", film, 90}, {"Q32", "Heron", person, 2}}, "Q32"},
		{"nobody said the kind, and there are two", "Thing", []page{{"Q31", "Heron", film, 20}, {"Q32", "Heron", song, 15}}, ""},
		{"nobody said the kind, and one is famous", "Thing", []page{{"Q31", "Heron", film, 2}, {"Q32", "Heron", song, 80}}, "Q32"},
	} {
		t.Run(c.name, func(t *testing.T) {
			wikidata(t, &site{pages: c.pages})
			g := build(t, [][3]string{{"heron", "Heron", c.kind}}, nil)
			if _, err := g.Grow(t.Context(), 5, quiet); err != nil {
				t.Fatal(err)
			}
			page, about := matched(t, g, "heron")
			if page != c.want || (about != "") != (c.want != "") {
				t.Errorf("matched with %q (%q), want %q", page, about, c.want)
			}
			var links int
			_ = g.DB.QueryRow(`SELECT count(*) FROM links WHERE a = 'heron' OR b = 'heron'`).Scan(&links)
			if (links > 0) != (c.want != "") {
				t.Errorf("%d links", links)
			}
		})
	}
}

func TestAKnownPageIsUsedWithoutSearching(t *testing.T) {
	s := &site{pages: []page{{"Q31", "The Heron", "Q11424", 90}}}
	wikidata(t, s)
	g := build(t, [][3]string{{"heron", "The Heron", "Listening device"}, {"song", "The Heron", "Song"}}, nil)
	if _, err := g.DB.Exec(`UPDATE nodes SET wd = CASE id WHEN 'heron' THEN 'Q40' ELSE '-' END`); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Grow(t.Context(), 5, quiet); err != nil {
		t.Fatal(err)
	}
	if page, about := matched(t, g, "heron"); page != "Q40" || about != "film Q40" {
		t.Errorf("the pinned one: %q %q", page, about)
	}
	if page, about := matched(t, g, "song"); page != "-" || about != "" {
		t.Errorf("the one without a page: %q %q", page, about)
	}
	if slices.Contains(s.asked, "wbsearchentities") {
		t.Errorf("asked %q", s.asked)
	}
	if id, about, _, err := g.Facts(t.Context(), "heron", "The Heron"); err != nil || id != "Q40" || about != "film Q40" {
		t.Errorf("its facts come from %q %q %v", id, about, err)
	}
	if id, _, _, err := g.Facts(t.Context(), "song", "The Heron"); err != nil || id != "" {
		t.Errorf("facts about something without a page: %q %v", id, err)
	}
}

func TestThingsAreJoinedByTheirPage(t *testing.T) {
	// Both films are directed by Q900, which Wikidata calls by its full name. There's a song of the same name as well.
	s := &site{called: map[string]page{"Q900": {label: "Nadia Heron", class: "Q5"}, "Q1000": {label: "Boats", class: "Q7366"}}}
	wikidata(t, s)
	g := build(t, [][3]string{{"nadia", "NADIA", "Person"}, {"boats", "Boats", "Topic"}, {"Q10", "Film 0", "Film"}}, nil)
	if _, err := g.DB.Exec(`UPDATE nodes SET wd = CASE id WHEN 'nadia' THEN 'Q900' WHEN 'Q10' THEN 'Q10' ELSE '-' END, looked = id <> 'Q10'`); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Grow(t.Context(), 1, quiet); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := g.DB.QueryRow(`SELECT count(*) FROM links WHERE a = 'Q10' AND b = 'nadia' AND how = 'directed by'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("the director under another name: %d links, %v", n, err)
	}
	if err := g.DB.QueryRow(`SELECT count(*) FROM links WHERE a = 'Q1000' AND b = 'Q10'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("the song isn't the topic: %d links, %v", n, err)
	}
	// The same person came in under both names before their page was known.
	if _, err := g.DB.Exec(`UPDATE nodes SET wd = '' WHERE id = 'nadia'; INSERT INTO nodes (id, label, kind, wd) VALUES ('Q900', 'Nadia Heron', 'Person', 'Q900'); INSERT INTO links (a, b, how, source, found) VALUES ('boats', 'Q900', 'named after', 'https://a.example/', 1)`); err != nil {
		t.Fatal(err)
	}
	tx, err := g.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(store.Pin(t.Context(), tx, "nadia", "Q900"), tx.Commit()); err != nil {
		t.Fatal(err)
	}
	if err := g.DB.QueryRow(`SELECT count(*) FROM links WHERE b = 'nadia' AND a IN ('boats', 'Q10') AND NOT EXISTS (SELECT 1 FROM nodes WHERE id = 'Q900')`).Scan(&n); err != nil || n != 2 {
		t.Errorf("two names, one person: %d links, %v", n, err)
	}
}

func TestOrdinaryWordsAreNotAMention(t *testing.T) {
	g := build(t, [][3]string{{"zayn", "Zayn Malik", "Person"}, {"Q1", "Wrong", "Song"}, {"Q2", "voice", "Thing"}, {"Q3", "Kunal Nayyar", "Person"}, {"Q4", "First Time", "Single"}, {"Q5", "Kunal Nayyar", "Album"}, {"Q6", "A show", "Show"}}, [][3]string{{"Q3", "Q6", "with"}, {"Q1", "zayn", "performed by"}, {"Q4", "zayn", "performed by"}})
	for text, want := range map[string][]string{
		"When Maps Go Wrong . Map Men":                   nil,
		"The government passed the bill by voice vote":   nil,
		"Zayn Malik sings Wrong live for the first time": {"First Time", "Wrong", "Zayn Malik"},
		"Kunal Nayyar on his first time on a stage":      {"Kunal Nayyar"},
		"wrong":                    {"Wrong"},
		"A tour with Kunal Nayyar": {"Kunal Nayyar"},
	} {
		var got []string
		for _, n := range g.Named(text) {
			got = append(got, n.Label)
			if n.ID == "Q5" {
				t.Errorf("%q names the album, not the person", text)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%q names %q, want %q", text, got, want)
		}
	}
}

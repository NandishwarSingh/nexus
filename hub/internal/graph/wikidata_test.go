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

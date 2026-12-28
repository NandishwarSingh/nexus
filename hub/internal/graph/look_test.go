package graph

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

func addMentions(t testing.TB, g *Graph, items map[string][]string, off map[string]bool) {
	t.Helper()
	tx, err := g.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT OR IGNORE INTO topics (id, name, slot) VALUES ('look', 'Look', 'like')`); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	for id, ns := range items {
		fit := 1
		if off[id] {
			fit = 0
		}
		if _, err := tx.Exec(`INSERT INTO items (id, topic, kind, title, url, date, added, fit) VALUES (?, 'look', 'article', ?, ?, 1, 1, ?)`, id, id, "https://example.test/"+id, fit); err != nil {
			tx.Rollback()
			t.Fatal(err)
		}
		for _, nid := range ns {
			if _, err := tx.Exec(`INSERT INTO mentions (item, node) VALUES (?, ?)`, id, nid); err != nil {
				tx.Rollback()
				t.Fatal(err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func lookChain(t *testing.T) *Graph {
	t.Helper()
	return build(t,
		[][3]string{{"a", "Alpha", "Thing"}, {"b", "Beta", "Person"}, {"c", "Gamma", "Thing"}, {"d", "Delta", "Place"}},
		[][3]string{{"a", "b", "ab"}, {"b", "c", "bc"}, {"c", "d", "cd"}})
}

func lookRing(t *testing.T) *Graph {
	t.Helper()
	return build(t,
		[][3]string{{"r0", "R0", "Thing"}, {"r1", "R1", "Thing"}, {"r2", "R2", "Thing"}, {"r3", "R3", "Thing"}},
		[][3]string{{"r0", "r1", "01"}, {"r1", "r2", "12"}, {"r2", "r3", "23"}, {"r3", "r0", "30"}})
}

func lookWays(t *testing.T) *Graph {
	t.Helper()
	return build(t,
		[][3]string{{"a", "A", "Thing"}, {"b", "B", "Thing"}, {"c", "C", "Thing"}, {"d", "D", "Thing"}, {"e", "E", "Thing"}},
		[][3]string{{"a", "b", "ab"}, {"b", "c", "bc"}, {"c", "d", "cd"}, {"a", "e", "ae"}, {"e", "d", "ed"}})
}

func lookTwoIslands(t *testing.T) *Graph {
	t.Helper()
	return build(t,
		[][3]string{{"a", "Alpha", "Thing"}, {"b", "Beta", "Thing"}, {"c", "Gamma", "Thing"}, {"d", "Echo", "Thing"}, {"e", "Delta", "Thing"}, {"z", "Zeta", "Thing"}},
		[][3]string{{"a", "b", "ab"}, {"b", "c", "bc"}, {"d", "e", "de"}})
}

func lookStar(t *testing.T) *Graph {
	t.Helper()
	return build(t,
		[][3]string{{"c", "Center", "Thing"}, {"l1", "Leaf One", "Thing"}, {"l2", "Leaf Two", "Thing"}, {"l3", "Leaf Three", "Thing"}},
		[][3]string{{"c", "l1", "c1"}, {"c", "l2", "c2"}, {"c", "l3", "c3"}})
}

func lookDouble(t *testing.T) *Graph {
	t.Helper()
	return build(t,
		[][3]string{{"a", "A", "Thing"}, {"b", "B", "Thing"}, {"c", "C", "Thing"}},
		[][3]string{{"a", "b", "one"}, {"a", "b", "two"}, {"b", "c", "bc"}})
}

func lookSelf(t *testing.T) *Graph {
	t.Helper()
	return build(t,
		[][3]string{{"s", "Self", "Thing"}, {"t", "Target", "Thing"}},
		[][3]string{{"s", "s", "loop"}, {"s", "t", "st"}})
}

func idsOf(ns []Node) []string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = n.ID
	}
	return out
}

func TestReach(t *testing.T) {
	chain := lookChain(t)
	empty := build(t, nil, nil)
	cases := []struct {
		name      string
		g         *Graph
		id        string
		steps     int
		most      int
		kind      string
		want      []string
		wantSteps []int
		wantMore  int
		wantLinks int
		wantOK    bool
	}{
		{"nearest then connected", chain, "b", 1, 10, "", []string{"b", "c", "a"}, []int{0, 1, 1}, 0, 2, true},
		{"kind case ignored", chain, "a", 2, 10, "pErSoN", []string{"a", "b"}, []int{0, 1}, 0, 1, true},
		{"walks through others", chain, "a", 2, 10, "thing", []string{"a", "c"}, []int{0, 2}, 0, 0, true},
		{"steps clamped high", chain, "a", 99, 2, "", []string{"a", "b", "c"}, []int{0, 1, 2}, 1, 2, true},
		{"steps clamped low", chain, "a", -4, 10, "", []string{"a", "b"}, []int{0, 1}, 0, 1, true},
		{"most zero", chain, "b", 3, 0, "", []string{"b"}, []int{0}, 3, 0, true},
		{"unknown id", chain, "nobody", 1, 5, "", nil, nil, 0, 0, false},
		{"empty map", empty, "nobody", 1, 5, "", nil, nil, 0, 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, links, more, ok := c.g.Reach(c.id, c.steps, c.most, c.kind)
			if ok != c.wantOK {
				t.Fatalf("ok = %v, want %v", ok, c.wantOK)
			}
			if len(links) != c.wantLinks {
				t.Fatalf("links = %d, want %d: %v", len(links), c.wantLinks, links)
			}
			if more != c.wantMore {
				t.Fatalf("more = %d, want %d", more, c.wantMore)
			}
			if len(out) != len(c.want) {
				t.Fatalf("out = %v, want %v", out, c.want)
			}
			for i := range out {
				if out[i].ID != c.want[i] || out[i].Steps != c.wantSteps[i] {
					t.Fatalf("out[%d] = %s steps %d, want %s steps %d", i, out[i].ID, out[i].Steps, c.want[i], c.wantSteps[i])
				}
			}
		})
	}
}

func TestRoutes(t *testing.T) {
	chain := lookChain(t)
	ring := lookRing(t)
	ways := lookWays(t)
	star := lookStar(t)
	double := lookDouble(t)
	self := lookSelf(t)
	empty := build(t, nil, nil)
	cases := []struct {
		name     string
		g        *Graph
		from, to string
		most     int
		longest  int
		wantHows [][]string
	}{
		{"chain", chain, "a", "d", 10, 3, [][]string{{"ab", "bc", "cd"}}},
		{"chain too short", chain, "a", "d", 10, 2, nil},
		{"chain longest clamps", chain, "a", "d", 10, 99, [][]string{{"ab", "bc", "cd"}}},
		{"chain longest clamps low", chain, "a", "d", 10, 0, nil},
		{"chain direct", chain, "a", "b", 10, 1, [][]string{{"ab"}}},
		{"ring two ways", ring, "r0", "r2", 10, 2, [][]string{{"01", "12"}, {"30", "23"}}},
		{"ring most one", ring, "r0", "r2", 1, 2, [][]string{{"01", "12"}}},
		{"shortest first", ways, "a", "d", 10, 4, [][]string{{"ae", "ed"}, {"ab", "bc", "cd"}}},
		{"star", star, "l1", "l2", 10, 2, [][]string{{"c1", "c2"}}},
		{"double link uses first", double, "a", "b", 10, 1, [][]string{{"one"}}},
		{"self link ignored", self, "s", "t", 10, 2, [][]string{{"st"}}},
		{"same thing", ring, "r0", "r0", 10, 4, nil},
		{"unknown id", ring, "r0", "nobody", 10, 4, nil},
		{"empty map", empty, "a", "b", 10, 4, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := c.g.Routes(c.from, c.to, c.most, c.longest)
			if len(got) != len(c.wantHows) {
				t.Fatalf("got %d routes, want %d: %v", len(got), len(c.wantHows), got)
			}
			for i := range got {
				hows := make([]string, len(got[i]))
				for j, l := range got[i] {
					hows[j] = l.How
				}
				if strings.Join(hows, ",") != strings.Join(c.wantHows[i], ",") {
					t.Fatalf("route %d = %v, want %v", i, hows, c.wantHows[i])
				}
			}
		})
	}
}

func TestGroups(t *testing.T) {
	empty := build(t, nil, nil)
	unlinked := build(t, [][3]string{{"a", "A", "Thing"}, {"b", "B", "Thing"}}, nil)
	chain := lookChain(t)
	star := lookStar(t)
	islands := lookTwoIslands(t)
	double := lookDouble(t)
	self := lookSelf(t)
	cases := []struct {
		name      string
		g         *Graph
		wantNames []string
		wantIDs   [][]string
		wantLinks []int
	}{
		{"empty map", empty, nil, nil, nil},
		{"no links left out", unlinked, nil, nil, nil},
		{"chain one group", chain, []string{"Beta"}, [][]string{{"b", "c", "a", "d"}}, []int{3}},
		{"star named by centre", star, []string{"Center"}, [][]string{{"c", "l1", "l3", "l2"}}, []int{3}},
		{"two islands", islands, []string{"Beta", "Delta"}, [][]string{{"b", "a", "c"}, {"e", "d"}}, []int{2, 1}},
		{"double links counted", double, []string{"B"}, [][]string{{"b", "a", "c"}}, []int{3}},
		{"self link", self, []string{"Self"}, [][]string{{"s", "t"}}, []int{2}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := c.g.Groups()
			if len(got) != len(c.wantNames) {
				t.Fatalf("got %d groups, want %d: %+v", len(got), len(c.wantNames), got)
			}
			for i, grp := range got {
				if grp.Name != c.wantNames[i] {
					t.Fatalf("group %d name = %q, want %q", i, grp.Name, c.wantNames[i])
				}
				ids := idsOf(grp.Nodes)
				if strings.Join(ids, ",") != strings.Join(c.wantIDs[i], ",") {
					t.Fatalf("group %d nodes = %v, want %v", i, ids, c.wantIDs[i])
				}
				if grp.Links != c.wantLinks[i] {
					t.Fatalf("group %d links = %d, want %d", i, grp.Links, c.wantLinks[i])
				}
				if grp.Nodes == nil {
					t.Fatal("nil nodes slice")
				}
			}
		})
	}
}

func TestBridges(t *testing.T) {
	empty := build(t, nil, nil)
	chain := lookChain(t)
	star := lookStar(t)
	islands := lookTwoIslands(t)
	double := lookDouble(t)
	self := lookSelf(t)
	cases := []struct {
		name      string
		g         *Graph
		most      int
		wantIDs   []string
		wantShare []float64
		wantJoins [][]string
	}{
		{"empty map", empty, 10, nil, nil, nil},
		{"chain", chain, 10, []string{"b", "c"}, []float64{1, 1}, [][]string{{"Beta"}, {"Beta"}}},
		{"chain most one", chain, 1, []string{"b"}, []float64{1}, [][]string{{"Beta"}}},
		{"star centre", star, 10, []string{"c"}, []float64{1}, [][]string{{"Center"}}},
		{"two islands", islands, 10, []string{"b"}, []float64{1}, [][]string{{"Beta"}}},
		{"double link once", double, 10, []string{"b"}, []float64{1}, [][]string{{"B"}}},
		{"self link none", self, 10, nil, nil, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := c.g.Bridges(c.most)
			if len(got) != len(c.wantIDs) {
				t.Fatalf("got %d bridges, want %d: %+v", len(got), len(c.wantIDs), got)
			}
			for i, b := range got {
				if b.ID != c.wantIDs[i] {
					t.Fatalf("bridge %d id = %s, want %s", i, b.ID, c.wantIDs[i])
				}
				if diff := b.Share - c.wantShare[i]; diff > 1e-9 || diff < -1e-9 {
					t.Fatalf("bridge %d share = %v, want %v", i, b.Share, c.wantShare[i])
				}
				if strings.Join(b.Joins, ",") != strings.Join(c.wantJoins[i], ",") {
					t.Fatalf("bridge %d joins = %v, want %v", i, b.Joins, c.wantJoins[i])
				}
				if b.Joins == nil {
					t.Fatal("nil joins slice")
				}
			}
		})
	}
}

func TestTogether(t *testing.T) {
	nodes := [][3]string{
		{"a", "Alice", "Person"}, {"b", "Bob", "Person"}, {"c", "Carol", "Person"}, {"d", "Dave", "Person"},
		{"e", "Eve", "Person"}, {"f", "Frank", "Person"}, {"g", "Gale", "Person"}, {"h", "Hank", "Person"},
		{"i", "Iris", "Person"}, {"j", "Jack", "Person"}, {"k", "Kate", "Person"}, {"l", "Liam", "Person"},
		{"m", "Mona", "Person"},
	}
	g := build(t, nodes, [][3]string{{"a", "b", "knows"}})
	big := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m"}
	addMentions(t, g, map[string][]string{
		"i1": {"a", "b", "c"},
		"i2": {"a", "b", "d"},
		"i3": {"a", "c"},
		"i4": {"a", "c"},
		"i5": {"a", "d"},
		"i6": big,
	}, map[string]bool{"i5": true})

	empty := build(t, nil, nil)
	cases := []struct {
		name     string
		g        *Graph
		least    int
		most     int
		wantAB   [][2]string
		wantBoth []int
		wantItem [][]string
		wantStr  []float64
	}{
		{
			"ordered by score", g, 1, 10,
			[][2]string{{"Alice", "Carol"}, {"Bob", "Dave"}, {"Alice", "Dave"}, {"Bob", "Carol"}},
			[]int{3, 1, 1, 1},
			[][]string{{"i1", "i3", "i4"}, {"i2"}, {"i2"}, {"i1"}},
			[]float64{1, 2, 1, 2.0 / 3},
		},
		{
			"least and most", g, 2, 10,
			[][2]string{{"Alice", "Carol"}},
			[]int{3},
			[][]string{{"i1", "i3", "i4"}},
			[]float64{1},
		},
		{
			"most caps", g, 1, 2,
			[][2]string{{"Alice", "Carol"}, {"Bob", "Dave"}},
			[]int{3, 1},
			[][]string{{"i1", "i3", "i4"}, {"i2"}},
			[]float64{1, 2},
		},
		{"empty map", empty, 1, 10, nil, nil, nil, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := c.g.Together(t.Context(), c.least, c.most)
			if err != nil {
				t.Fatal(err)
			}
			if got == nil {
				t.Fatal("nil pairs slice")
			}
			if len(got) != len(c.wantAB) {
				t.Fatalf("got %d pairs, want %d: %+v", len(got), len(c.wantAB), got)
			}
			for i, p := range got {
				if p.A.Label != c.wantAB[i][0] || p.B.Label != c.wantAB[i][1] {
					t.Fatalf("pair %d = %s/%s, want %v", i, p.A.Label, p.B.Label, c.wantAB[i])
				}
				if p.Both != c.wantBoth[i] {
					t.Fatalf("pair %d both = %d, want %d", i, p.Both, c.wantBoth[i])
				}
				if diff := p.Strength - c.wantStr[i]; diff > 1e-9 || diff < -1e-9 {
					t.Fatalf("pair %d strength = %v, want %v", i, p.Strength, c.wantStr[i])
				}
				if strings.Join(p.Items, ",") != strings.Join(c.wantItem[i], ",") {
					t.Fatalf("pair %d items = %v, want %v", i, p.Items, c.wantItem[i])
				}
				if p.Items == nil {
					t.Fatal("nil items slice")
				}
			}
		})
	}

	t.Run("caps items", func(t *testing.T) {
		g := build(t, [][3]string{{"x", "Xavier", "Person"}, {"y", "Yara", "Person"}}, nil)
		items := map[string][]string{}
		for i := range 6 {
			items[fmt.Sprint("m", i)] = []string{"x", "y"}
		}
		addMentions(t, g, items, nil)
		got, err := g.Together(t.Context(), 1, 10)
		if err != nil || len(got) != 1 {
			t.Fatalf("got %v, %v", got, err)
		}
		want := []string{"m0", "m1", "m2", "m3", "m4"}
		if strings.Join(got[0].Items, ",") != strings.Join(want, ",") {
			t.Fatalf("items = %v, want %v", got[0].Items, want)
		}
	})

	t.Run("json names and slices", func(t *testing.T) {
		got, err := g.Together(t.Context(), 1, 1)
		if err != nil || len(got) != 1 {
			t.Fatalf("got %v, %v", got, err)
		}
		b, err := json.Marshal(got[0])
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		if !strings.Contains(s, `"a":`) || !strings.Contains(s, `"b":`) || !strings.Contains(s, `"both":`) || !strings.Contains(s, `"strength":`) {
			t.Fatalf("bad json: %s", s)
		}
	})

	t.Run("ctx cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := g.Together(ctx, 1, 10); err == nil {
			t.Fatal("want an error from a cancelled context")
		}
	})
}

func TestGaps(t *testing.T) {
	empty := build(t, nil, nil)
	chain := lookChain(t)
	ring := lookRing(t)
	islands := lookTwoIslands(t)
	star := lookStar(t)
	double := lookDouble(t)
	self := lookSelf(t)
	cases := []struct {
		name        string
		g           *Graph
		most        int
		wantIslands [][]string
		wantLoose   []string
	}{
		{"empty map", empty, 10, nil, nil},
		{"chain one part", chain, 10, nil, []string{"a", "d"}},
		{"ring one part", ring, 10, nil, nil},
		{"two islands", islands, 10, [][]string{{"b", "a", "c"}, {"e", "d"}}, []string{"a", "e", "d", "c", "z"}},
		{"two islands most one", islands, 1, [][]string{{"b", "a", "c"}}, []string{"a"}},
		{"star one part", star, 10, nil, []string{"l1", "l3", "l2"}},
		{"double link", double, 10, nil, []string{"c"}},
		{"self link", self, 10, nil, []string{"t"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := c.g.Gaps(c.most)
			if got.Islands == nil || got.Loose == nil {
				t.Fatal("nil slices")
			}
			if len(got.Islands) != len(c.wantIslands) {
				t.Fatalf("got %d islands, want %d: %+v", len(got.Islands), len(c.wantIslands), got.Islands)
			}
			for i, isl := range got.Islands {
				ids := idsOf(isl)
				if strings.Join(ids, ",") != strings.Join(c.wantIslands[i], ",") {
					t.Fatalf("island %d = %v, want %v", i, ids, c.wantIslands[i])
				}
			}
			gotLoose := idsOf(got.Loose)
			if strings.Join(gotLoose, ",") != strings.Join(c.wantLoose, ",") {
				t.Fatalf("loose = %v, want %v", gotLoose, c.wantLoose)
			}
		})
	}

	t.Run("empty json slices", func(t *testing.T) {
		b, err := json.Marshal(empty.Gaps(10))
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != `{"islands":[],"loose":[]}` {
			t.Fatalf("json = %s", b)
		}
	})

	t.Run("topic then label", func(t *testing.T) {
		g := build(t,
			[][3]string{{"a", "Alpha", "Thing"}, {"b", "Zeta", "Thing"}, {"c", "Mid", "Thing"}, {"d", "Beta", "Thing"}},
			nil)
		if _, err := g.DB.Exec(`UPDATE nodes SET topic = 'art' WHERE id = 'd'; UPDATE nodes SET topic = 'bo' WHERE id = 'b'; UPDATE nodes SET topic = '-' WHERE id = 'c'`); err != nil {
			t.Fatal(err)
		}
		if err := g.Reload(t.Context()); err != nil {
			t.Fatal(err)
		}
		got := g.Gaps(10)
		want := []string{"d", "b", "a", "c"}
		if ids := idsOf(got.Loose); strings.Join(ids, ",") != strings.Join(want, ",") {
			t.Fatalf("loose = %v, want %v", ids, want)
		}
		if len(got.Islands) != 0 {
			t.Fatalf("unlinked things made islands: %v", got.Islands)
		}
	})

	t.Run("island cap", func(t *testing.T) {
		var nodes, links [][3]string
		for i := range 15 {
			nodes = append(nodes, [3]string{fmt.Sprint("n", i), fmt.Sprintf("T%02d", i), "Thing"})
		}
		for i := range 14 {
			links = append(links, [3]string{fmt.Sprint("n", i), fmt.Sprint("n", i+1), "next"})
		}
		nodes = append(nodes, [3]string{"p", "P", "Thing"}, [3]string{"q", "Q", "Thing"})
		links = append(links, [3]string{"p", "q", "next"})
		got := build(t, nodes, links).Gaps(10)
		if len(got.Islands) != 2 {
			t.Fatalf("got %d islands, want 2", len(got.Islands))
		}
		if len(got.Islands[0]) != 12 || got.Islands[0][0].ID != "n1" {
			t.Fatalf("big island = %v", idsOf(got.Islands[0]))
		}
	})
}

func TestLookFastOnLargeGraph(t *testing.T) {
	r := rand.New(rand.NewPCG(11, 12))
	const n = 2000
	nodes := make([][3]string, 0, n)
	kinds := []string{"Thing", "Person", "Place"}
	for k := range n {
		nodes = append(nodes, [3]string{fmt.Sprint("n", k), fmt.Sprintf("Thing %04d", k), kinds[k%3]})
	}
	links := make([][3]string, 0, 6000)
	for k := range 6000 {
		a, b := r.IntN(n), r.IntN(n)
		if a == b {
			b = (b + 1) % n
		}
		links = append(links, [3]string{fmt.Sprint("n", a), fmt.Sprint("n", b), fmt.Sprint("h", k)})
	}
	g := build(t, nodes, links)
	items := map[string][]string{}
	for i := range 300 {
		seen := map[int]bool{}
		var ids []string
		for len(ids) < 5 {
			k := r.IntN(n)
			if seen[k] {
				continue
			}
			seen[k] = true
			ids = append(ids, fmt.Sprint("n", k))
		}
		items[fmt.Sprint("i", i)] = ids
	}
	addMentions(t, g, items, nil)
	checks := []struct {
		name string
		run  func()
	}{
		{"reach", func() { g.Reach("n1", 3, 100, "") }},
		{"routes", func() { g.Routes("n1", "n1999", 20, 6) }},
		{"groups", func() { g.Groups() }},
		{"bridges", func() { g.Bridges(20) }},
		{"together", func() {
			if _, err := g.Together(t.Context(), 1, 20); err != nil {
				t.Fatal(err)
			}
		}},
		{"gaps", func() { g.Gaps(20) }},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			at := time.Now()
			c.run()
			if d := time.Since(at); d > 3*time.Second {
				t.Fatalf("%s took %v", c.name, d)
			}
		})
	}
}

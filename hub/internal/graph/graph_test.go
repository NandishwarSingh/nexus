package graph

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"testing"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

func build(t testing.TB, nodes [][3]string, links [][3]string) *Graph {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	tx, _ := db.Begin()
	for _, n := range nodes {
		if _, err := tx.Exec(`INSERT INTO nodes (id, label, kind) VALUES (?,?,?)`, n[0], n[1], n[2]); err != nil {
			t.Fatal(err)
		}
	}
	for _, l := range links {
		if _, err := tx.Exec(`INSERT INTO links (a, b, how, source, found) VALUES (?,?,?,'test',1) ON CONFLICT DO NOTHING`, l[0], l[1], l[2]); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	g := &Graph{DB: db}
	if err := g.Reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	return g
}

func small(t *testing.T) *Graph {
	return build(t, [][3]string{{"s", "Sherlock Holmes", "Character"}, {"t", "Theremin", "Instrument"}, {"l", "Leon Theremin", "Person"}, {"b", "The Thing", "Bug"}, {"k", "Karen Aujla", "Singer"}, {"h", "Thor", "Character"}},
		[][3]string{{"s", "t", "plays"}, {"t", "l", "invented by"}, {"l", "b", "made"}})
}

func TestPathShowsItsLinks(t *testing.T) {
	g := small(t)
	n, l := g.Path("s", "b")
	if len(n) != 4 || len(l) != 3 || n[0].ID != "s" || n[3].ID != "b" || l[0].How != "plays" || l[2].How != "made" {
		t.Fatalf("%v %v", n, l)
	}
	if n, _ := g.Path("s", "k"); n != nil {
		t.Fatalf("found a way where there is none: %v", n)
	}
	if n, _ := g.Path("s", "nobody"); n != nil {
		t.Fatal("found a way to nobody")
	}
}

func TestNamesInText(t *testing.T) {
	g := small(t)
	got := map[string]bool{}
	for _, n := range g.Named("Leon Theremin's bug, and why Sherlock Holmes plays. Not Thor, not Karen Smith.") {
		got[n.ID] = true
	}
	if !got["l"] || !got["s"] || !got["t"] || got["h"] || got["k"] || got["b"] {
		t.Fatalf("%v", got)
	}
}

func TestSpreadReachesTheNearFirst(t *testing.T) {
	n := small(t).Spread(map[string]float64{"s": 1}, 5)
	if len(n) != 3 || n[0].ID != "t" {
		t.Fatalf("%v", n)
	}
}

func TestLinksNeedASource(t *testing.T) {
	g := small(t)
	if _, err := g.DB.Exec(`INSERT INTO links (a, b, how, source, found) VALUES ('s','k','likes','',1)`); err == nil {
		t.Fatal("a link without a source got in")
	}
}

func TestAHundredThousandLinks(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	var nodes, links [][3]string
	for k := range 30000 {
		nodes = append(nodes, [3]string{fmt.Sprint("n", k), fmt.Sprintf("Thing Number %d", k), "Thing"})
	}
	for range 100000 {
		links = append(links, [3]string{fmt.Sprint("n", r.IntN(30000)), fmt.Sprint("n", r.IntN(30000)), "near"})
	}
	g := build(t, nodes, links)
	for what, f := range map[string]func(){
		"path":   func() { g.Path("n1", "n29999") },
		"around": func() { g.Around("n5", 40) },
		"spread": func() { g.Spread(map[string]float64{"n1": 1, "n2": 1}, 20) },
	} {
		at := time.Now()
		f()
		if d := time.Since(at); d > 300*time.Millisecond {
			t.Errorf("%s took %v", what, d)
		}
	}
}

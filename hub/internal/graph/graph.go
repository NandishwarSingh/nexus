// Package graph is the map: people, works, topics and places, and how they are connected.
package graph

import (
	"cmp"
	"context"
	_ "embed"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

type Node struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Kind  string `json:"kind"`
	About string `json:"about,omitempty"`
	Img   string `json:"img,omitempty"`
	Topic string `json:"topic,omitempty"`
	Links int    `json:"links"`
	// Wikidata is the id of its page there: empty when it isn't known, store.NoPage when there is none.
	Wikidata string `json:"-"`
}

type Link struct {
	A      string `json:"a"`
	B      string `json:"b"`
	How    string `json:"how"`
	Source string `json:"source"`
}

type edge struct {
	to   int32
	link int32
}

// Graph is a copy of the map in memory. Reload after the links change.
type Graph struct {
	DB *store.DB

	mu    sync.RWMutex
	nodes []Node
	links []Link
	at    map[string]int32
	next  [][]edge
	names map[string][]int32 // first word of a name, lower case
}

func (g *Graph) Reload(ctx context.Context) error {
	rows, err := g.DB.QueryContext(ctx, `SELECT id, label, kind, about, img, topic, wd FROM nodes`)
	if err != nil {
		return err
	}
	var nodes []Node
	at := map[string]int32{}
	names := map[string][]int32{}
	for rows.Next() {
		var n Node
		if err := rows.Scan(&n.ID, &n.Label, &n.Kind, &n.About, &n.Img, &n.Topic, &n.Wikidata); err != nil {
			rows.Close()
			return err
		}
		at[n.ID] = int32(len(nodes))
		if w := split(n.Label); len(w) > 0 {
			names[w[0]] = append(names[w[0]], int32(len(nodes)))
		}
		nodes = append(nodes, n)
	}
	rows.Close()
	rows, err = g.DB.QueryContext(ctx, `SELECT a, b, how, source FROM links`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var links []Link
	next := make([][]edge, len(nodes))
	for rows.Next() {
		var l Link
		if err := rows.Scan(&l.A, &l.B, &l.How, &l.Source); err != nil {
			return err
		}
		a, b := at[l.A], at[l.B]
		k := int32(len(links))
		links = append(links, l)
		next[a] = append(next[a], edge{b, k})
		next[b] = append(next[b], edge{a, k})
		nodes[a].Links++
		nodes[b].Links++
	}
	g.mu.Lock()
	g.nodes, g.links, g.at, g.next, g.names = nodes, links, at, next, names
	g.mu.Unlock()
	return rows.Err()
}

func split(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) })
}

func (g *Graph) Size() (nodes, links int) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return len(g.nodes), len(g.links)
}

// Around gives a thing with its best-connected neighbours, at most n of them, and the links among all of them.
func (g *Graph) Around(id string, n int) (out []Node, links []Link, more int, ok bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	c, ok := g.at[id]
	if !ok {
		return nil, nil, 0, false
	}
	seen := map[int32]bool{c: true}
	var near []int32
	for _, e := range g.next[c] {
		if !seen[e.to] {
			seen[e.to] = true
			near = append(near, e.to)
		}
	}
	slices.SortFunc(near, func(a, b int32) int {
		return cmp.Or(g.nodes[b].Links-g.nodes[a].Links, strings.Compare(g.nodes[a].Label, g.nodes[b].Label))
	})
	if len(near) > n {
		more = len(near) - n
		near = near[:n]
	}
	in := map[int32]bool{c: true}
	out = append(out, g.nodes[c])
	for _, k := range near {
		in[k] = true
		out = append(out, g.nodes[k])
	}
	used := map[int32]bool{}
	for k := range in {
		for _, e := range g.next[k] {
			if in[e.to] && !used[e.link] {
				used[e.link] = true
				links = append(links, g.links[e.link])
			}
		}
	}
	return out, links, more, true
}

// All gives the n best-connected things and the links between them, for the whole map.
func (g *Graph) All(n int, want func(Node) bool) (out []Node, links []Link) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	order := make([]int32, 0, len(g.nodes))
	for k := range g.nodes {
		if g.nodes[k].Links > 0 && want(g.nodes[k]) {
			order = append(order, int32(k))
		}
	}
	slices.SortFunc(order, func(a, b int32) int {
		return cmp.Or(g.nodes[b].Links-g.nodes[a].Links, strings.Compare(g.nodes[a].ID, g.nodes[b].ID))
	})
	in := map[int32]bool{}
	for _, k := range order[:min(n, len(order))] {
		in[k] = true
		out = append(out, g.nodes[k])
	}
	for _, l := range g.links {
		if in[g.at[l.A]] && in[g.at[l.B]] {
			links = append(links, l)
		}
	}
	return
}

// Path finds the shortest way from one thing to another, with the link behind every step.
func (g *Graph) Path(from, to string) ([]Node, []Link) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	a, ok1 := g.at[from]
	b, ok2 := g.at[to]
	if !ok1 || !ok2 {
		return nil, nil
	}
	back := make([]edge, len(g.nodes))
	seen := make([]bool, len(g.nodes))
	seen[a] = true
	for queue := []int32{a}; len(queue) > 0 && !seen[b]; {
		k := queue[0]
		queue = queue[1:]
		for _, e := range g.next[k] {
			if !seen[e.to] {
				seen[e.to] = true
				back[e.to] = edge{k, e.link}
				queue = append(queue, e.to)
			}
		}
	}
	if !seen[b] {
		return nil, nil
	}
	nodes := []Node{g.nodes[b]}
	var links []Link
	for k := b; k != a; k = back[k].to {
		links = append(links, g.links[back[k].link])
		nodes = append(nodes, g.nodes[back[k].to])
	}
	slices.Reverse(nodes)
	slices.Reverse(links)
	return nodes, links
}

// Spread lets importance run from the start through the links and gives back what it reaches (personalised PageRank).
func (g *Graph) Spread(start map[string]float64, n int) []Node {
	g.mu.RLock()
	defer g.mu.RUnlock()
	base := make([]float64, len(g.nodes))
	total := 0.0
	for id, w := range start {
		if k, ok := g.at[id]; ok {
			base[k] += w
			total += w
		}
	}
	if total == 0 {
		return nil
	}
	for k := range base {
		base[k] /= total
	}
	p := slices.Clone(base)
	for range 12 {
		q := make([]float64, len(p))
		for k, v := range p {
			if v == 0 {
				continue
			}
			if d := len(g.next[k]); d > 0 {
				for _, e := range g.next[k] {
					q[e.to] += 0.7 * v / float64(d)
				}
			} else {
				q[k] += 0.7 * v
			}
		}
		for k := range q {
			q[k] += 0.3 * base[k]
		}
		p = q
	}
	order := make([]int, 0, 64)
	for k, v := range p {
		if v > 1e-6 && base[k] == 0 {
			order = append(order, k)
		}
	}
	slices.SortFunc(order, func(a, b int) int { return cmp.Compare(p[b], p[a]) })
	var out []Node
	for _, k := range order[:min(n, len(order))] {
		out = append(out, g.nodes[k])
	}
	return out
}

// plainWords are names too ordinary to be matched in running text.
var plainWords = map[string]bool{"show": true, "home": true, "love": true, "film": true, "music": true, "news": true, "india": true, "hindi": true, "english": true, "science": true, "one": true, "the thing": true, "friends": true, "life": true}

// ordinary are the words that are written small in at least four of some five thousand posts from three sites or more.
// Wikidata brings in songs called "Wrong" and "For You", and most texts with those words aren't about the songs.
var ordinary = func() map[string]bool {
	out := map[string]bool{}
	for w := range strings.FieldsSeq(ordinaryWords) {
		out[w] = true
	}
	return out
}()

//go:embed ordinary.txt
var ordinaryWords string

// Named finds the things whose full name appears in a text. A name of one short or ordinary word doesn't count.
// A name from Wikidata that is made of ordinary words counts when the text also names something tied to it.
func (g *Graph) Named(text string) []Node {
	g.mu.RLock()
	defer g.mu.RUnlock()
	w := split(text)
	var found, unsure []int32
	used := map[int32]bool{}
	called := map[string]int{} // where in found the thing of this name is
	for k := range w {
		for _, i := range g.names[w[k]] {
			n := split(g.nodes[i].Label)
			if used[i] || len(n) > len(w)-k || !slices.Equal(n, w[k:k+len(n)]) {
				continue
			}
			l := strings.Join(n, " ")
			if plainWords[l] || len(n) == 1 && len([]rune(l)) < 5 {
				continue
			}
			used[i] = true
			// A person and their first album can share a name. The text means the one with a topic, or the best known one.
			if at, ok := called[l]; ok {
				if a, b := g.nodes[found[at]], g.nodes[i]; a.Topic == "" && (b.Topic != "" || b.Links > a.Links) {
					found[at] = i
				}
				continue
			}
			called[l] = len(found)
			found = append(found, i)
		}
	}
	for _, i := range found {
		n := split(g.nodes[i].Label)
		if store.IsQ(g.nodes[i].ID) && len(n) <= 3 && len(n) < len(w) && !slices.ContainsFunc(n, func(x string) bool { return !ordinary[x] }) {
			unsure = append(unsure, i)
		}
	}
	var out []Node
	for _, i := range found {
		if slices.Contains(unsure, i) && !slices.ContainsFunc(g.next[i], func(e edge) bool { return used[e.to] && !slices.Contains(unsure, e.to) }) {
			continue
		}
		out = append(out, g.nodes[i])
	}
	return out
}

// Lookup finds things by the start of their name, for the search box.
func (g *Graph) Lookup(q string, n int) []Node {
	g.mu.RLock()
	defer g.mu.RUnlock()
	q = strings.Join(split(q), " ")
	if q == "" {
		return nil
	}
	var out []Node
	for _, x := range g.nodes {
		l := strings.Join(split(x.Label), " ")
		if l == q || strings.HasPrefix(l, q+" ") || strings.Contains(" "+l+" ", " "+q+" ") {
			out = append(out, x)
		}
	}
	slices.SortFunc(out, func(a, b Node) int {
		ea, eb := strings.EqualFold(a.Label, q), strings.EqualFold(b.Label, q)
		if ea != eb {
			if ea {
				return -1
			}
			return 1
		}
		return b.Links - a.Links
	})
	return out[:min(n, len(out))]
}

func (g *Graph) Get(id string) (Node, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	k, ok := g.at[id]
	if !ok {
		return Node{}, false
	}
	return g.nodes[k], true
}

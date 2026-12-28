package graph

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
)

type Far struct {
	Node
	Steps int `json:"steps"`
}

// Reach walks out from a thing up to a few steps and lists what it finds, nearest first.
func (g *Graph) Reach(id string, steps, most int, kind string) (out []Far, links []Link, more int, ok bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	start, ok := g.at[id]
	if !ok {
		return nil, nil, 0, false
	}
	steps = min(max(steps, 1), 3)
	most = max(most, 0)
	dist := make([]int32, len(g.nodes))
	for i := range dist {
		dist[i] = -1
	}
	dist[start] = 0
	q := []int32{start}
	for i := 0; i < len(q); i++ {
		k := q[i]
		if dist[k] >= int32(steps) {
			continue
		}
		for _, e := range g.next[k] {
			if dist[e.to] == -1 {
				dist[e.to] = dist[k] + 1
				q = append(q, e.to)
			}
		}
	}
	var near []int32
	for k := range g.nodes {
		if int32(k) == start || dist[k] < 0 || dist[k] > int32(steps) {
			continue
		}
		if kind != "" && !strings.EqualFold(g.nodes[k].Kind, kind) {
			continue
		}
		near = append(near, int32(k))
	}
	slices.SortFunc(near, func(a, b int32) int {
		return cmp.Or(cmp.Compare(dist[a], dist[b]), cmp.Compare(g.nodes[b].Links, g.nodes[a].Links), g.idxCmp(a, b))
	})
	if len(near) > most {
		more = len(near) - most
		near = near[:most]
	}
	out = make([]Far, 0, 1+len(near))
	out = append(out, Far{Node: g.nodes[start], Steps: 0})
	in := map[int32]bool{start: true}
	for _, k := range near {
		in[k] = true
		out = append(out, Far{Node: g.nodes[k], Steps: int(dist[k])})
	}
	for _, l := range g.links {
		a, ok1 := g.at[l.A]
		b, ok2 := g.at[l.B]
		if ok1 && ok2 && in[a] && in[b] {
			links = append(links, l)
		}
	}
	slices.SortFunc(links, func(a, b Link) int { return g.linkCmp(a, b) })
	return out, links, more, true
}

type route struct {
	nodes []int32
	links []Link
}

// Routes lists simple ways from one thing to another, shortest first.
func (g *Graph) Routes(from, to string, most, longest int) [][]Link {
	g.mu.RLock()
	defer g.mu.RUnlock()
	a, ok1 := g.at[from]
	b, ok2 := g.at[to]
	if !ok1 || !ok2 || a == b {
		return nil
	}
	most = min(max(most, 1), 20)
	longest = min(max(longest, 1), 6)
	adj := make([][]edge, len(g.nodes))
	for k := range g.nodes {
		first := make(map[int32]int32, len(g.next[k]))
		for _, e := range g.next[k] {
			if e.to == int32(k) {
				continue
			}
			if old, ok := first[e.to]; !ok || e.link < old {
				first[e.to] = e.link
			}
		}
		for nbr, link := range first {
			adj[k] = append(adj[k], edge{nbr, link})
		}
		slices.SortFunc(adj[k], func(x, y edge) int { return g.idxCmp(x.to, y.to) })
	}
	// How far everything is from the end keeps the search from going where no way leads in time.
	left := make([]int, len(g.nodes))
	for i := range left {
		left[i] = longest + 1
	}
	left[b] = 0
	for q := []int32{b}; len(q) > 0; q = q[1:] {
		for _, e := range adj[q[0]] {
			if left[e.to] > longest && left[q[0]] < longest {
				left[e.to] = left[q[0]] + 1
				q = append(q, e.to)
			}
		}
	}
	visited := make([]bool, len(g.nodes))
	nodePath := []int32{a}
	var linkPath []Link
	visited[a] = true
	var routes []route
	tries := 0
	var walk func(v int32, exactly int)
	walk = func(v int32, exactly int) {
		if v == b {
			if len(linkPath) == exactly {
				routes = append(routes, route{nodes: slices.Clone(nodePath), links: slices.Clone(linkPath)})
			}
			return
		}
		for _, e := range adj[v] {
			if tries >= 200000 {
				return
			}
			tries++
			if visited[e.to] || len(linkPath)+1+left[e.to] > exactly {
				continue
			}
			visited[e.to] = true
			nodePath = append(nodePath, e.to)
			linkPath = append(linkPath, g.links[e.link])
			walk(e.to, exactly)
			linkPath = linkPath[:len(linkPath)-1]
			nodePath = nodePath[:len(nodePath)-1]
			visited[e.to] = false
		}
	}
	// One length after the other, so the short ways are found before a dense map uses up the tries.
	for n := left[a]; n <= longest && len(routes) < most; n++ {
		walk(a, n)
	}
	if len(routes) == 0 {
		return nil
	}
	slices.SortFunc(routes, func(x, y route) int {
		if c := cmp.Compare(len(x.links), len(y.links)); c != 0 {
			return c
		}
		for i := 0; i < len(x.nodes) && i < len(y.nodes); i++ {
			if c := g.idxCmp(x.nodes[i], y.nodes[i]); c != 0 {
				return c
			}
		}
		return cmp.Compare(len(x.nodes), len(y.nodes))
	})
	if len(routes) > most {
		routes = routes[:most]
	}
	out := make([][]Link, 0, len(routes))
	for _, r := range routes {
		out = append(out, r.links)
	}
	return out
}

type Group struct {
	Name  string `json:"name"`
	Nodes []Node `json:"nodes"`
	Links int    `json:"links"`
}

// Groups splits the map into communities by label propagation.
func (g *Graph) Groups() []Group {
	g.mu.RLock()
	defer g.mu.RUnlock()
	groups, _ := g.groupingLocked(g.adjLocked())
	return groups
}

type Bridge struct {
	Node
	Share float64  `json:"share"`
	Joins []string `json:"joins"`
}

// Bridges finds the things most shortest ways pass through.
func (g *Graph) Bridges(most int) []Bridge {
	g.mu.RLock()
	defer g.mu.RUnlock()
	out := make([]Bridge, 0)
	if most <= 0 || len(g.nodes) == 0 {
		return out
	}
	adj := g.adjLocked()
	groups, groupOf := g.groupingLocked(adj)
	n := len(g.nodes)
	bc := make([]float64, n)
	order := make([]int32, n)
	for i := range order {
		order[i] = int32(i)
	}
	slices.SortFunc(order, func(a, b int32) int { return g.idxCmp(a, b) })
	step := 1
	if n > 3000 {
		// Sampling keeps dense maps from spending minutes on every source.
		step = (n + 2999) / 3000
	}
	dist := make([]int32, n)
	for i := range dist {
		dist[i] = -1
	}
	sigma := make([]float64, n)
	delta := make([]float64, n)
	pred := make([][]int32, n)
	stack := make([]int32, 0, n)
	queue := make([]int32, 0, n)
	for si := 0; si < n; si += step {
		s := order[si]
		queue = queue[:0]
		stack = stack[:0]
		dist[s] = 0
		sigma[s] = 1
		delta[s] = 0
		pred[s] = pred[s][:0]
		queue = append(queue, s)
		for qi := 0; qi < len(queue); qi++ {
			v := queue[qi]
			stack = append(stack, v)
			for _, w := range adj[v] {
				if dist[w] == -1 {
					dist[w] = dist[v] + 1
					sigma[w] = 0
					delta[w] = 0
					pred[w] = pred[w][:0]
					queue = append(queue, w)
				}
				if dist[w] == dist[v]+1 {
					sigma[w] += sigma[v]
					pred[w] = append(pred[w], v)
				}
			}
		}
		for i := len(stack) - 1; i >= 0; i-- {
			w := stack[i]
			for _, v := range pred[w] {
				delta[v] += (sigma[v] / sigma[w]) * (1 + delta[w])
			}
			if w != s {
				bc[w] += delta[w]
			}
		}
		for _, v := range stack {
			dist[v] = -1
			sigma[v] = 0
			delta[v] = 0
			pred[v] = pred[v][:0]
		}
	}
	maxBc := 0.0
	for _, v := range bc {
		if v > maxBc {
			maxBc = v
		}
	}
	if maxBc <= 0 {
		return out
	}
	type cand struct {
		idx int32
		val float64
	}
	var list []cand
	for k, v := range bc {
		if v > 0 {
			list = append(list, cand{int32(k), v})
		}
	}
	slices.SortFunc(list, func(a, b cand) int {
		return cmp.Or(cmp.Compare(b.val, a.val), g.idxCmp(a.idx, b.idx))
	})
	if len(list) > most {
		list = list[:most]
	}
	for _, c := range list {
		seen := map[string]bool{}
		for _, w := range adj[c.idx] {
			if gi := groupOf[w]; gi >= 0 {
				seen[groups[gi].Name] = true
			}
		}
		joins := make([]string, 0, len(seen))
		for name := range seen {
			joins = append(joins, name)
		}
		slices.Sort(joins)
		out = append(out, Bridge{Node: g.nodes[c.idx], Share: c.val / maxBc, Joins: joins})
	}
	return out
}

type Pair struct {
	A        Node     `json:"a"`
	B        Node     `json:"b"`
	Both     int      `json:"both"`
	Strength float64  `json:"strength"`
	Items    []string `json:"items"`
}

// Together finds pairs of things mentioned by the same items but never linked.
func (g *Graph) Together(ctx context.Context, least, most int) ([]Pair, error) {
	rows, err := g.DB.QueryContext(ctx, `SELECT m.item, m.node FROM mentions m JOIN items i ON i.id = m.item WHERE i.fit = 1`)
	if err != nil {
		return nil, fmt.Errorf("read mentions: %w", err)
	}
	defer rows.Close()
	byItem := map[string]map[string]bool{}
	for rows.Next() {
		var item, node string
		if err := rows.Scan(&item, &node); err != nil {
			return nil, fmt.Errorf("scan mention: %w", err)
		}
		if byItem[item] == nil {
			byItem[item] = map[string]bool{}
		}
		byItem[item][node] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read mentions: %w", err)
	}
	total := 0
	nodeCount := map[string]int{}
	type pairKey struct{ a, b string }
	bothItems := map[pairKey][]string{}
	for item, set := range byItem {
		if len(set) > 12 {
			continue
		}
		total++
		ids := make([]string, 0, len(set))
		for id := range set {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			nodeCount[id]++
		}
		for i := 0; i < len(ids); i++ {
			for j := i + 1; j < len(ids); j++ {
				k := pairKey{ids[i], ids[j]}
				bothItems[k] = append(bothItems[k], item)
			}
		}
	}
	out := make([]Pair, 0)
	if len(bothItems) == 0 || most <= 0 {
		return out, nil
	}
	type scored struct {
		p     Pair
		score float64
	}
	var list []scored
	g.mu.RLock()
	linked := make(map[pairKey]bool, len(g.links))
	for _, l := range g.links {
		a, b := l.A, l.B
		if a > b {
			a, b = b, a
		}
		linked[pairKey{a, b}] = true
	}
	for key, itemIDs := range bothItems {
		if linked[key] {
			continue
		}
		both := len(itemIDs)
		if both < least {
			continue
		}
		ai, okA := g.at[key.a]
		bi, okB := g.at[key.b]
		if !okA || !okB {
			continue
		}
		ca, cb := nodeCount[key.a], nodeCount[key.b]
		if ca == 0 || cb == 0 || total == 0 {
			continue
		}
		strength := float64(both) * float64(total) / (float64(ca) * float64(cb))
		a, b := g.nodes[ai], g.nodes[bi]
		if nodeCmp(a, b) > 0 {
			a, b = b, a
		}
		items := slices.Clone(itemIDs)
		slices.Sort(items)
		if len(items) > 5 {
			items = items[:5]
		}
		if items == nil {
			items = []string{}
		}
		list = append(list, scored{
			p:     Pair{A: a, B: b, Both: both, Strength: strength, Items: items},
			score: float64(both) * math.Log1p(strength),
		})
	}
	g.mu.RUnlock()
	slices.SortFunc(list, func(x, y scored) int {
		return cmp.Or(
			cmp.Compare(y.score, x.score),
			nodeCmp(x.p.A, y.p.A),
			nodeCmp(x.p.B, y.p.B),
		)
	})
	if len(list) > most {
		list = list[:most]
	}
	for _, s := range list {
		out = append(out, s.p)
	}
	return out, nil
}

type Gaps struct {
	Islands [][]Node `json:"islands"`
	Loose   []Node   `json:"loose"`
}

// Gaps lists separate parts of the map and things hanging off the edge.
func (g *Graph) Gaps(most int) Gaps {
	g.mu.RLock()
	defer g.mu.RUnlock()
	out := Gaps{Islands: make([][]Node, 0), Loose: make([]Node, 0)}
	if most <= 0 {
		return out
	}
	adj := g.adjLocked()
	seen := make([]bool, len(g.nodes))
	type comp struct {
		members []int32
		size    int
	}
	var comps []comp
	parts := 0
	for start := range g.nodes {
		if seen[start] {
			continue
		}
		seen[start] = true
		q := []int32{int32(start)}
		for i := 0; i < len(q); i++ {
			k := q[i]
			for _, w := range adj[k] {
				if !seen[w] {
					seen[w] = true
					q = append(q, w)
				}
			}
		}
		parts++
		if len(q) == 1 && g.nodes[q[0]].Links == 0 {
			continue
		}
		slices.SortFunc(q, func(a, b int32) int {
			return cmp.Or(cmp.Compare(g.nodes[b].Links, g.nodes[a].Links), g.idxCmp(a, b))
		})
		comps = append(comps, comp{members: q, size: len(q)})
	}
	if parts > 1 {
		slices.SortFunc(comps, func(a, b comp) int {
			return cmp.Or(cmp.Compare(b.size, a.size), g.idxCmp(a.members[0], b.members[0]))
		})
		if len(comps) > most {
			comps = comps[:most]
		}
		out.Islands = make([][]Node, 0, len(comps))
		for _, c := range comps {
			nodes := make([]Node, 0, min(12, len(c.members)))
			for _, m := range c.members[:min(12, len(c.members))] {
				nodes = append(nodes, g.nodes[m])
			}
			out.Islands = append(out.Islands, nodes)
		}
	}
	var loose []Node
	for k := range g.nodes {
		if l := g.nodes[k].Links; l == 0 || l == 1 {
			loose = append(loose, g.nodes[k])
		}
	}
	slices.SortFunc(loose, func(a, b Node) int {
		ta := a.Topic != "" && a.Topic != "-"
		tb := b.Topic != "" && b.Topic != "-"
		if ta != tb {
			if ta {
				return -1
			}
			return 1
		}
		return nodeCmp(a, b)
	})
	if len(loose) > most {
		loose = loose[:most]
	}
	if loose != nil {
		out.Loose = loose
	}
	return out
}

func nodeCmp(a, b Node) int {
	return cmp.Or(strings.Compare(a.Label, b.Label), strings.Compare(a.ID, b.ID))
}

func (g *Graph) idxCmp(a, b int32) int {
	return nodeCmp(g.nodes[a], g.nodes[b])
}

func (g *Graph) linkCmp(a, b Link) int {
	return cmp.Or(
		g.idxCmp(g.at[a.A], g.at[b.A]),
		g.idxCmp(g.at[a.B], g.at[b.B]),
		strings.Compare(a.How, b.How),
		strings.Compare(a.Source, b.Source),
	)
}

func (g *Graph) adjLocked() [][]int32 {
	adj := make([][]int32, len(g.nodes))
	for k := range g.nodes {
		seen := map[int32]bool{}
		for _, e := range g.next[k] {
			if e.to == int32(k) || seen[e.to] {
				continue
			}
			seen[e.to] = true
			adj[k] = append(adj[k], e.to)
		}
		slices.SortFunc(adj[k], func(a, b int32) int { return g.idxCmp(a, b) })
	}
	return adj
}

func (g *Graph) groupingLocked(adj [][]int32) ([]Group, []int32) {
	n := len(g.nodes)
	lbl := make([]int32, n)
	order := make([]int32, n)
	for i := range n {
		lbl[i] = int32(i)
		order[i] = int32(i)
	}
	slices.SortFunc(order, func(a, b int32) int { return g.idxCmp(a, b) })
	for range 30 {
		changed := false
		for _, k := range order {
			if len(adj[k]) == 0 {
				continue
			}
			cnt := make(map[int32]int, len(adj[k]))
			best := int32(-1)
			bestCount := 0
			for _, w := range adj[k] {
				l := lbl[w]
				cnt[l]++
				c := cnt[l]
				if best < 0 || c > bestCount || (c == bestCount && g.idxCmp(l, best) < 0) {
					best = l
					bestCount = c
				}
			}
			if best >= 0 && lbl[k] != best {
				lbl[k] = best
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	byLabel := map[int32][]int32{}
	for _, k := range order {
		byLabel[lbl[k]] = append(byLabel[lbl[k]], k)
	}
	type comm struct{ members []int32 }
	var comms []comm
	rawOf := make([]int32, n)
	for i := range rawOf {
		rawOf[i] = -1
	}
	for _, members := range byLabel {
		if len(members) == 1 && g.nodes[members[0]].Links == 0 {
			continue
		}
		slices.SortFunc(members, func(a, b int32) int {
			return cmp.Or(cmp.Compare(g.nodes[b].Links, g.nodes[a].Links), g.idxCmp(a, b))
		})
		idx := int32(len(comms))
		for _, m := range members {
			rawOf[m] = idx
		}
		comms = append(comms, comm{members: members})
	}
	counts := make([]int, len(comms))
	for _, l := range g.links {
		a, ok1 := g.at[l.A]
		b, ok2 := g.at[l.B]
		if ok1 && ok2 && rawOf[a] >= 0 && rawOf[a] == rawOf[b] {
			counts[rawOf[a]]++
		}
	}
	raw := make([]Group, len(comms))
	for i, c := range comms {
		nodes := make([]Node, 0, len(c.members))
		for _, m := range c.members {
			nodes = append(nodes, g.nodes[m])
		}
		raw[i] = Group{Name: nodes[0].Label, Nodes: nodes, Links: counts[i]}
	}
	idxOrder := make([]int, len(raw))
	for i := range idxOrder {
		idxOrder[i] = i
	}
	slices.SortFunc(idxOrder, func(a, b int) int {
		ga, gb := raw[a], raw[b]
		return cmp.Or(
			cmp.Compare(len(gb.Nodes), len(ga.Nodes)),
			strings.Compare(ga.Name, gb.Name),
			strings.Compare(ga.Nodes[0].ID, gb.Nodes[0].ID),
		)
	})
	groups := make([]Group, len(raw))
	groupOf := make([]int32, n)
	for i := range groupOf {
		groupOf[i] = -1
	}
	for pos, idx := range idxOrder {
		groups[pos] = raw[idx]
		for _, m := range comms[idx].members {
			groupOf[m] = int32(pos)
		}
	}
	return groups, groupOf
}

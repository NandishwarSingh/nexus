package mcpd

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/NandishwarSingh/nexus/hub/internal/graph"
	"github.com/NandishwarSingh/nexus/hub/internal/hub"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

func (s server) mapTools(m *mcp.Server) {
	mcp.AddTool(m, &mcp.Tool{Name: "map_view", Annotations: readOnly, Description: "The whole map at once: every person, work, place and idea on it and every link, best connected first. Narrow it down by topic or kind. Ask again with the next number for more."}, s.mapView)
	mcp.AddTool(m, &mcp.Tool{Name: "map_around", Annotations: readOnly, Description: "What a thing is connected to on the map, one to three steps out, with the source of every link and the items here that name it."}, s.around)
	mcp.AddTool(m, &mcp.Tool{Name: "map_routes", Annotations: readOnly, Description: "Every way on the map from one thing to another, the shortest first, with the source of every link."}, s.routes)
	mcp.AddTool(m, &mcp.Tool{Name: "map_groups", Annotations: readOnly, Description: "How the map is built: its groups, the best connected things, and the things that hold two groups together."}, s.groups)
	mcp.AddTool(m, &mcp.Tool{Name: "map_hidden", Annotations: readOnly, Description: "Hidden links: things that keep turning up in the same items but have no link on the map. Read the items to find out what joins them, then add it with map_add."}, s.hidden)
	mcp.AddTool(m, &mcp.Tool{Name: "map_gaps", Annotations: readOnly, Description: "What's missing on the map: parts nothing joins to the rest, things with hardly a link, and things nobody looked up yet."}, s.gaps)
	mcp.AddTool(m, &mcp.Tool{Name: "map_add", Annotations: changes, Description: "Add a thing to the map, or new links to one that's there. Every link needs the page or item that says so."}, s.mapAdd)
	mcp.AddTool(m, &mcp.Tool{Name: "map_change", Annotations: changes, Description: "Set a wrong link right, or take a link or a thing off the map. It can be undone."}, s.mapChange)
	mcp.AddTool(m, &mcp.Tool{Name: "map_grow", Annotations: adds, Description: "Look things up on Wikidata right now and add what it knows about them to the map. Takes a second or two for each."}, s.grow)
}

type thing struct {
	Name  string `json:"name"`
	Kind  string `json:"kind,omitempty"`
	About string `json:"about,omitempty"`
	Topic string `json:"topic,omitempty"`
	Links int    `json:"links"`
	Steps int    `json:"steps,omitempty"`
	// Wikidata is the page its facts come from, so a wrong match can be seen.
	Wikidata string `json:"wikidata,omitempty"`
}

func asThing(n graph.Node) thing {
	if n.Topic == "-" {
		n.Topic = ""
	}
	if n.Wikidata == store.NoPage {
		n.Wikidata = ""
	}
	return thing{Name: n.Label, Kind: n.Kind, About: n.About, Topic: n.Topic, Links: n.Links, Wikidata: n.Wikidata}
}

func things(l []graph.Node) []thing {
	out := make([]thing, 0, len(l))
	for _, n := range l {
		out = append(out, asThing(n))
	}
	return out
}

type linkOut struct {
	From   string `json:"from"`
	How    string `json:"how"`
	To     string `json:"to"`
	Source string `json:"source"`
}

func (s server) links(l []graph.Link) []linkOut {
	out := make([]linkOut, 0, len(l))
	for _, x := range l {
		out = append(out, linkOut{s.label(x.A), x.How, s.label(x.B), x.Source})
	}
	return out
}

type viewIn struct {
	Topic string `json:"topic,omitempty" jsonschema:"a topic's id or name; leave out for all"`
	Kind  string `json:"kind,omitempty" jsonschema:"such as Person or Film; leave out for all"`
	From  int    `json:"from,omitempty" jsonschema:"the number to start at, 0 for the best connected"`
	Count int    `json:"count,omitempty" jsonschema:"how many things, 150 when left out and 400 at most"`
}
type viewOut struct {
	Total  int            `json:"total" jsonschema:"how many things there are in all"`
	Kinds  map[string]int `json:"kinds"`
	Things []thing        `json:"things"`
	Links  []linkOut      `json:"links" jsonschema:"every link between the things listed"`
	Next   int            `json:"next,omitempty"`
}

func (s server) mapView(ctx context.Context, _ *mcp.CallToolRequest, in viewIn) (*mcp.CallToolResult, viewOut, error) {
	topic := ""
	if in.Topic != "" {
		ts, err := s.DB.Topics(ctx)
		if err != nil {
			return nil, viewOut{}, err
		}
		for _, t := range ts {
			if t.ID == in.Topic || strings.EqualFold(t.Name, in.Topic) {
				topic = t.ID
			}
		}
		if topic == "" {
			return nil, viewOut{}, errors.New("there is no such topic")
		}
	}
	o := viewOut{Kinds: map[string]int{}}
	nodes, links := s.Graph.All(1<<30, func(n graph.Node) bool { return topic == "" || n.Topic == topic })
	for _, n := range nodes {
		o.Kinds[cmp.Or(n.Kind, "Thing")]++
	}
	if in.Kind != "" {
		nodes = slices.DeleteFunc(nodes, func(n graph.Node) bool { return !strings.EqualFold(n.Kind, in.Kind) })
	}
	o.Total = len(nodes)
	at := min(max(in.From, 0), len(nodes))
	end := min(at+min(max(cmp.Or(in.Count, 150), 1), 400), len(nodes))
	if end < len(nodes) {
		o.Next = end
	}
	here := map[string]bool{}
	for _, n := range nodes[at:end] {
		here[n.ID] = true
	}
	o.Things = things(nodes[at:end])
	o.Links = s.links(slices.DeleteFunc(links, func(l graph.Link) bool { return !here[l.A] || !here[l.B] }))
	return nil, o, nil
}

type aroundIn struct {
	Name  string `json:"name" jsonschema:"the name of the thing"`
	Steps int    `json:"steps,omitempty" jsonschema:"how far to look: 1, 2 or 3 links; 1 when left out"`
	Kind  string `json:"kind,omitempty" jsonschema:"only things of this kind, such as Person or Film"`
	Count int    `json:"count,omitempty" jsonschema:"how many things, 40 when left out and 200 at most"`
}
type aroundOut struct {
	thing
	Things []thing   `json:"things" jsonschema:"what it's connected to, the nearest first"`
	Links  []linkOut `json:"links"`
	More   int       `json:"more,omitempty" jsonschema:"how many things were left out"`
	Items  []item    `json:"items" jsonschema:"what's here about it"`
}

func (s server) around(ctx context.Context, _ *mcp.CallToolRequest, in aroundIn) (*mcp.CallToolResult, aroundOut, error) {
	id, err := s.node(in.Name)
	if err != nil {
		return nil, aroundOut{}, err
	}
	far, links, more, ok := s.Graph.Reach(id, cmp.Or(in.Steps, 1), min(max(cmp.Or(in.Count, 40), 1), 200), in.Kind)
	if !ok {
		return nil, aroundOut{}, errors.New("it isn't on the map any more")
	}
	o := aroundOut{thing: asThing(far[0].Node), Things: []thing{}, Links: s.links(links), More: more, Items: short(s.About(ctx, id, 10))}
	for _, f := range far[1:] {
		t := asThing(f.Node)
		t.Steps = f.Steps
		o.Things = append(o.Things, t)
	}
	return nil, o, nil
}

type routesIn struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Most    int    `json:"most,omitempty" jsonschema:"how many ways, 6 when left out and 20 at most"`
	Longest int    `json:"longest,omitempty" jsonschema:"the most links a way may have, 5 when left out and 6 at most"`
}
type routesOut struct {
	Routes [][]linkOut `json:"routes"`
	Say    string      `json:"say,omitempty"`
}

func (s server) routes(_ context.Context, _ *mcp.CallToolRequest, in routesIn) (*mcp.CallToolResult, routesOut, error) {
	a, err := s.node(in.From)
	if err != nil {
		return nil, routesOut{}, err
	}
	b, err := s.node(in.To)
	if err != nil {
		return nil, routesOut{}, err
	}
	o := routesOut{Routes: [][]linkOut{}}
	for _, r := range s.Graph.Routes(a, b, cmp.Or(in.Most, 6), cmp.Or(in.Longest, 5)) {
		o.Routes = append(o.Routes, s.links(r))
	}
	if len(o.Routes) == 0 {
		o.Say = "Nothing on the map joins the two within that many links. map_grow on both may find what does, and map_add adds what you know."
	}
	return nil, o, nil
}

type groupOut struct {
	Name   string   `json:"name" jsonschema:"the best connected thing in it"`
	Size   int      `json:"size"`
	Links  int      `json:"links"`
	Things []string `json:"things" jsonschema:"the best connected first"`
}
type bridgeOut struct {
	Name  string   `json:"name"`
	Share float64  `json:"share" jsonschema:"how much of the map goes through it; 1 is the most"`
	Joins []string `json:"joins" jsonschema:"the groups it holds together"`
}
type groupsOut struct {
	Groups  []groupOut  `json:"groups"`
	Hubs    []thing     `json:"hubs" jsonschema:"the best connected things on the map"`
	Bridges []bridgeOut `json:"bridges"`
}

func (s server) groups(_ context.Context, _ *mcp.CallToolRequest, _ none) (*mcp.CallToolResult, groupsOut, error) {
	o := groupsOut{Groups: []groupOut{}, Bridges: []bridgeOut{}}
	for _, g := range s.Graph.Groups() {
		x := groupOut{Name: g.Name, Size: len(g.Nodes), Links: g.Links, Things: []string{}}
		for _, n := range g.Nodes[:min(len(g.Nodes), 25)] {
			x.Things = append(x.Things, n.Label)
		}
		if o.Groups = append(o.Groups, x); len(o.Groups) == 40 {
			break
		}
	}
	top, _ := s.Graph.All(15, func(graph.Node) bool { return true })
	o.Hubs = things(top)
	for _, b := range s.Graph.Bridges(15) {
		o.Bridges = append(o.Bridges, bridgeOut{b.Label, float64(int(b.Share*100)) / 100, b.Joins})
	}
	return nil, o, nil
}

type hiddenIn struct {
	Least int `json:"least,omitempty" jsonschema:"in how many items they turn up together at least, 2 when left out"`
	Count int `json:"count,omitempty" jsonschema:"how many pairs, 25 when left out and 100 at most"`
}
type pairOut struct {
	One      string   `json:"one"`
	Other    string   `json:"other"`
	Together int      `json:"together" jsonschema:"in how many items both are named"`
	Strength float64  `json:"strength" jsonschema:"how many times more often than chance"`
	Items    []string `json:"items" jsonschema:"ids of some of those items"`
}
type hiddenOut struct {
	Pairs []pairOut `json:"pairs"`
}

func (s server) hidden(ctx context.Context, _ *mcp.CallToolRequest, in hiddenIn) (*mcp.CallToolResult, hiddenOut, error) {
	l, err := s.Graph.Together(ctx, max(cmp.Or(in.Least, 2), 1), min(max(cmp.Or(in.Count, 25), 1), 100))
	o := hiddenOut{Pairs: []pairOut{}}
	for _, p := range l {
		o.Pairs = append(o.Pairs, pairOut{p.A.Label, p.B.Label, p.Both, float64(int(p.Strength*10)) / 10, p.Items})
	}
	return nil, o, err
}

type gapsOut struct {
	Islands  [][]string `json:"islands" jsonschema:"parts of the map that nothing joins, the biggest first"`
	Loose    []thing    `json:"loose" jsonschema:"things with one link or none"`
	Unlooked []string   `json:"unlooked" jsonschema:"things nobody looked up yet; map_grow does that"`
}

func (s server) gaps(ctx context.Context, _ *mcp.CallToolRequest, _ none) (*mcp.CallToolResult, gapsOut, error) {
	g := s.Graph.Gaps(30)
	o := gapsOut{Islands: [][]string{}, Loose: things(g.Loose), Unlooked: []string{}}
	for _, l := range g.Islands {
		names := []string{}
		for _, n := range l {
			names = append(names, n.Label)
		}
		o.Islands = append(o.Islands, names)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT label FROM nodes WHERE looked = 0 AND kind <> 'Topic' ORDER BY topic = '', label LIMIT 60`)
	if err != nil {
		return nil, o, err
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, o, err
		}
		o.Unlooked = append(o.Unlooked, n)
	}
	return nil, o, rows.Err()
}

type addIn struct {
	Name  string        `json:"name" jsonschema:"the thing's usual name"`
	Kind  string        `json:"kind,omitempty" jsonschema:"one or two words, such as Person, Film, Band or Idea"`
	About string        `json:"about,omitempty" jsonschema:"what it is, in one short sentence"`
	Links []hub.NewLink `json:"links" jsonschema:"what it's tied to; at least one"`
}

func (s server) mapAdd(ctx context.Context, req *mcp.CallToolRequest, in addIn) (*mcp.CallToolResult, said, error) {
	if err := s.mayChange(); err != nil {
		return nil, said{}, err
	}
	say, id, err := s.AddThing(ctx, who(req), in.Name, in.Kind, in.About, in.Links)
	return nil, said{say, id}, err
}

type changeIn struct {
	Do     string `json:"do" jsonschema:"fix_link, remove_link or remove_thing"`
	From   string `json:"from" jsonschema:"the whole name of the first thing, or of the thing to remove"`
	To     string `json:"to,omitempty" jsonschema:"the whole name of the thing at the other end of the link"`
	Was    string `json:"was,omitempty" jsonschema:"what the link says now, needed when several join the two"`
	How    string `json:"how,omitempty" jsonschema:"for fix_link: what it should say"`
	Source string `json:"source,omitempty" jsonschema:"for fix_link: the page that says so"`
}

func (s server) mapChange(ctx context.Context, req *mcp.CallToolRequest, in changeIn) (*mcp.CallToolResult, said, error) {
	if err := s.mayChange(); err != nil {
		return nil, said{}, err
	}
	var say string
	var id int64
	var err error
	switch in.Do {
	case "fix_link":
		if in.How == "" && in.Source == "" {
			return nil, said{}, errors.New("say how it should read, or give a better source")
		}
		say, id, err = s.ChangeLink(ctx, who(req), in.From, in.To, in.Was, in.How, in.Source)
	case "remove_link":
		say, id, err = s.ChangeLink(ctx, who(req), in.From, in.To, in.Was, "", "")
	case "remove_thing":
		say, id, err = s.RemoveThing(ctx, who(req), in.From)
	default:
		err = errors.New("do is fix_link, remove_link or remove_thing")
	}
	return nil, said{say, id}, err
}

type growIn struct {
	Names []string `json:"names" jsonschema:"what to look up, by its usual name; 8 at most"`
}
type growOut struct {
	Did []said `json:"did"`
}

func (s server) grow(ctx context.Context, req *mcp.CallToolRequest, in growIn) (*mcp.CallToolResult, growOut, error) {
	if err := s.mayChange(); err != nil {
		return nil, growOut{}, err
	}
	if len(in.Names) == 0 || len(in.Names) > 8 {
		return nil, growOut{}, errors.New("name one to eight things")
	}
	o := growOut{Did: []said{}}
	for _, n := range in.Names {
		say, id, err := s.GrowThing(ctx, who(req), n)
		if err != nil {
			say = n + ": " + err.Error()
		}
		o.Did = append(o.Did, said{say, id})
	}
	return nil, o, nil
}

package mcpd

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/NandishwarSingh/nexus/hub/internal/fetch"
	"github.com/NandishwarSingh/nexus/hub/internal/hub"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// shortText cuts long text and says so, so the assistant knows there is more it didn't see.
func shortText(s string, n int) string {
	c := fetch.Cut(s, n)
	if c == s {
		return s
	}
	return c + " (cut short)"
}

func (s server) feedTools(m *mcp.Server) {
	mcp.AddTool(m, &mcp.Tool{Name: "home_feed", Annotations: readOnly, Description: "What the owner's Home feed would show right now, and why each thing is in it."}, s.feed)
	mcp.AddTool(m, &mcp.Tool{Name: "search", Annotations: readOnly, Description: "Search everything the hub brought in: articles, videos, songs, posts, films, podcasts. By words, topic, kind, maker and day, in any mix."}, s.search)
	mcp.AddTool(m, &mcp.Tool{Name: "newest", Annotations: readOnly, Description: "The newest items, of one topic or of all. Also lists the topics the owner follows."}, s.newest)
	mcp.AddTool(m, &mcp.Tool{Name: "read_item", Annotations: readOnly, Description: "The full text of one item, with what people said under it."}, s.item)
	mcp.AddTool(m, &mcp.Tool{Name: "similar", Annotations: readOnly, Description: "What's closest to one item, and what they have in common."}, s.similar)
	mcp.AddTool(m, &mcp.Tool{Name: "turned_away", Annotations: readOnly, Description: "What the quality check kept out in the last two weeks, and why."}, s.turned)
	mcp.AddTool(m, &mcp.Tool{Name: "let_in", Annotations: changes, Description: "Let something in that the quality check turned away."}, s.letIn)
	mcp.AddTool(m, &mcp.Tool{Name: "throw_out", Annotations: changes, Description: "Take a bad item out of the feed, with the reason. Not for things the owner added."}, s.throwOut)
	mcp.AddTool(m, &mcp.Tool{Name: "add_page", Annotations: adds, Description: "Put a web page or a YouTube video in the feed by its address. The hub reads it and keeps the text."}, s.addPage)
}

type countIn struct {
	Count int `json:"count,omitempty" jsonschema:"how many, 20 when left out and 50 at most"`
}
type itemsOut struct {
	Items []item `json:"items"`
	Total int    `json:"total,omitempty" jsonschema:"how many there are in all"`
	Next  int    `json:"next,omitempty" jsonschema:"ask again from this number for more"`
}

func (s server) feed(ctx context.Context, _ *mcp.CallToolRequest, in countIn) (*mcp.CallToolResult, itemsOut, error) {
	l, err := s.Peek(ctx, min(max(cmp.Or(in.Count, 20), 1), 50))
	o := itemsOut{Items: short(l)}
	for k, v := range l {
		o.Items[k].Why = v.Why
		o.Items[k].First = shortText(v.Lede, 600)
	}
	return nil, o, err
}

type searchIn struct {
	Query string `json:"query,omitempty" jsonschema:"words to look for; leave out to list everything that fits the rest"`
	Kind  string `json:"kind,omitempty" jsonschema:"article, video, song, post, film, podcast, picture, comic or program; leave out for all"`
	Topic string `json:"topic,omitempty" jsonschema:"a topic's id or name"`
	From  string `json:"from,omitempty" jsonschema:"part of the name of a maker, a site or a source"`
	Since string `json:"since,omitempty" jsonschema:"the first day, as 2026-12-31"`
	Until string `json:"until,omitempty" jsonschema:"the last day, as 2026-12-31"`
	Sort  string `json:"sort,omitempty" jsonschema:"new, old, liked or watched; the best match first when left out"`
	At    int    `json:"at,omitempty" jsonschema:"the number to start at"`
	Count int    `json:"count,omitempty" jsonschema:"how many, 20 when left out and 50 at most"`
}

// days reads the first and the last day of a search. The last day counts as a whole.
func days(since, until string) (a, b time.Time, err error) {
	if since != "" {
		if a, err = time.ParseInLocation(time.DateOnly, since, time.Local); err != nil {
			return a, b, errors.New("write days as 2026-12-31")
		}
	}
	if until != "" {
		if b, err = time.ParseInLocation(time.DateOnly, until, time.Local); err != nil {
			return a, b, errors.New("write days as 2026-12-31")
		}
		b = b.AddDate(0, 0, 1)
	}
	return a, b, nil
}

func (s server) search(ctx context.Context, _ *mcp.CallToolRequest, in searchIn) (*mcp.CallToolResult, itemsOut, error) {
	since, until, err := days(in.Since, in.Until)
	if err != nil {
		return nil, itemsOut{Items: []item{}}, err
	}
	n := min(max(cmp.Or(in.Count, 20), 1), 50)
	l, total, err := s.Search(ctx, hub.Query{Text: in.Query, Kind: in.Kind, Topic: in.Topic, From: in.From, Sort: in.Sort, Since: since, Until: until, At: in.At, N: n})
	o := itemsOut{Items: short(l), Total: total}
	if next := max(in.At, 0) + len(l); next < total {
		o.Next = next
	}
	return nil, o, err
}

type newestIn struct {
	Topic string `json:"topic,omitempty" jsonschema:"a topic's id; leave out for everything"`
}
type newestOut struct {
	Items  []item            `json:"items"`
	Topics map[string]string `json:"topics" jsonschema:"the id and name of every topic the owner follows"`
}

func (s server) newest(ctx context.Context, _ *mcp.CallToolRequest, in newestIn) (*mcp.CallToolResult, newestOut, error) {
	l, err := s.Newest(ctx, in.Topic, 15)
	if err != nil {
		return nil, newestOut{}, err
	}
	o := newestOut{Items: short(l), Topics: map[string]string{}}
	ts, err := s.DB.Topics(ctx)
	for _, t := range ts {
		if t.Weight > 0 {
			o.Topics[t.ID] = t.Name
		}
	}
	return nil, o, err
}

type similarIn struct {
	ID    string `json:"id" jsonschema:"the item's id"`
	Count int    `json:"count,omitempty" jsonschema:"how many, 12 when left out and 30 at most"`
}

func (s server) similar(ctx context.Context, _ *mcp.CallToolRequest, in similarIn) (*mcp.CallToolResult, itemsOut, error) {
	l, why, err := s.Similar(ctx, in.ID, min(max(cmp.Or(in.Count, 12), 1), 30))
	o := itemsOut{Items: short(l)}
	for k, v := range l {
		o.Items[k].Why = why[v.ID]
	}
	return nil, o, err
}

type turnedIn struct {
	Topic string `json:"topic,omitempty" jsonschema:"a topic's name; leave out for all"`
	Why   string `json:"why,omitempty" jsonschema:"only for this reason, as the counts name it"`
	Count int    `json:"count,omitempty" jsonschema:"how many, 40 when left out and 200 at most"`
}
type turnedOut struct {
	Reasons map[string]int  `json:"reasons" jsonschema:"every reason and how often it was given"`
	In      int             `json:"in" jsonschema:"how many things came in in the same time"`
	Waiting int             `json:"waiting" jsonschema:"how many are too new to tell"`
	Items   []store.Refused `json:"items"`
}

func (s server) turned(ctx context.Context, _ *mcp.CallToolRequest, in turnedIn) (*mcp.CallToolResult, turnedOut, error) {
	l, why, came, waiting, err := s.DB.TurnedAway(ctx, 1<<30)
	l = slices.DeleteFunc(l, func(r store.Refused) bool {
		return in.Topic != "" && !strings.EqualFold(r.Topic, in.Topic) || in.Why != "" && !strings.EqualFold(r.Why, in.Why)
	})
	return nil, turnedOut{Reasons: why, In: came, Waiting: waiting, Items: l[:min(len(l), min(max(cmp.Or(in.Count, 40), 1), 200))]}, err
}

func (s server) letIn(ctx context.Context, req *mcp.CallToolRequest, in byID) (*mcp.CallToolResult, said, error) {
	if err := s.mayChange(); err != nil {
		return nil, said{}, err
	}
	say, id, err := s.LetIn(ctx, who(req), in.ID)
	return nil, said{say, id}, err
}

type throwIn struct {
	ID  string `json:"id" jsonschema:"the item's id"`
	Why string `json:"why" jsonschema:"what's wrong with it, in a few words"`
}

func (s server) throwOut(ctx context.Context, req *mcp.CallToolRequest, in throwIn) (*mcp.CallToolResult, said, error) {
	if err := s.mayChange(); err != nil {
		return nil, said{}, err
	}
	say, id, err := s.ThrowOut(ctx, who(req), in.ID, in.Why)
	return nil, said{say, id}, err
}

type pageIn struct {
	URL   string `json:"url"`
	Topic string `json:"topic,omitempty" jsonschema:"a topic's id or name; the hub finds one when it's left out"`
}
type pageOut struct {
	said
	Item item `json:"item"`
}

func (s server) addPage(ctx context.Context, req *mcp.CallToolRequest, in pageIn) (*mcp.CallToolResult, pageOut, error) {
	if err := s.mayChange(); err != nil {
		return nil, pageOut{}, err
	}
	v, id, err := s.AddPage(ctx, who(req), in.URL, in.Topic)
	if err != nil {
		return nil, pageOut{}, err
	}
	return nil, pageOut{said{"Added " + v.Title, id}, short([]hub.View{v})[0]}, nil
}

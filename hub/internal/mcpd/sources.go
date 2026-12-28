package mcpd

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/NandishwarSingh/nexus/hub/internal/hub"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

func (s server) sourceTools(m *mcp.Server) {
	mcp.AddTool(m, &mcp.Tool{Name: "sources", Annotations: readOnly, Description: "Every place the hub reads, how much of each gets into the feed, and which are broken."}, s.sources)
	mcp.AddTool(m, &mcp.Tool{Name: "find_sources", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &yes}, Description: "Find places to follow: give a name to see what publishes about it, or a web address to find the feeds on that page or the channel behind it."}, s.findSources)
	mcp.AddTool(m, &mcp.Tool{Name: "test_source", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &yes}, Description: "Read a source once to see what it would bring, without following it."}, s.testSource)
	mcp.AddTool(m, &mcp.Tool{Name: "add_source", Annotations: adds, Description: "Follow a new source for a topic, on trial for two weeks. What it brings still has to pass the quality check. Try it with test_source first."}, s.addSource)
	mcp.AddTool(m, &mcp.Tool{Name: "change_source", Annotations: changes, Description: "Pause a source, take it up again, or change what its titles must and must never say."}, s.changeSource)
	mcp.AddTool(m, &mcp.Tool{Name: "add_topic", Annotations: changes, Description: "Make a new topic. Give it sources with add_source right after; it only shows once something is in it."}, s.addTopic)
	mcp.AddTool(m, &mcp.Tool{Name: "change_topic", Annotations: changes, Description: "Show more or less of a topic, stop it for now, or start it again."}, s.changeTopic)
	mcp.AddTool(m, &mcp.Tool{Name: "look_for", Annotations: adds, Description: "Ask the hub to go and find sources about something by itself tonight."}, s.look)
}

type sourcesIn struct {
	Topic  string `json:"topic,omitempty" jsonschema:"a topic's id"`
	Broken bool   `json:"broken,omitempty" jsonschema:"only the ones that don't answer"`
	Paused bool   `json:"paused,omitempty" jsonschema:"also the ones that are switched off"`
}
type sourcesOut struct {
	Sources []hub.SourceView `json:"sources"`
}

func (s server) sources(ctx context.Context, _ *mcp.CallToolRequest, in sourcesIn) (*mcp.CallToolResult, sourcesOut, error) {
	l, err := s.SourceList(ctx, in.Topic, in.Broken, in.Paused)
	return nil, sourcesOut{l}, err
}

type findSourcesIn struct {
	About string `json:"about" jsonschema:"a name, or the address of a page"`
}
type place struct {
	Kind  string `json:"kind"`
	URL   string `json:"url"`
	Title string `json:"title"`
}
type placesOut struct {
	What    string  `json:"what,omitempty" jsonschema:"what Wikidata says it is"`
	Sources []place `json:"sources"`
}

func (s server) findSources(ctx context.Context, _ *mcp.CallToolRequest, in findSourcesIn) (*mcp.CallToolResult, placesOut, error) {
	o := placesOut{Sources: []place{}}
	if in.About == "" || len(in.About) > 1000 {
		return nil, o, errors.New("give a name or an address")
	}
	l, what, err := s.FindSources(ctx, in.About)
	o.What = what
	for _, x := range l {
		o.Sources = append(o.Sources, place{x.Kind, x.URL, x.Title})
	}
	return nil, o, err
}

type sourceIn struct {
	Kind  string `json:"kind" jsonschema:"feed for any site's RSS or Atom, youtube, podcast, releases, bluesky, mastodon, lemmy, telegram, commons, arxiv or github"`
	URL   string `json:"url" jsonschema:"the address as find_sources gives it"`
	Title string `json:"title,omitempty"`
	Must  string `json:"must,omitempty" jsonschema:"a pattern a title has to match, such as kernel|driver"`
	Never string `json:"never,omitempty" jsonschema:"a pattern no title may match"`
}
type testOut struct {
	Items []item `json:"items"`
	Say   string `json:"say,omitempty"`
}

func (s server) testSource(ctx context.Context, _ *mcp.CallToolRequest, in sourceIn) (*mcp.CallToolResult, testOut, error) {
	o := testOut{Items: []item{}}
	l, err := s.Fetch.Try(ctx, store.Source{Kind: in.Kind, URL: in.URL, Title: in.Title, Must: in.Must, Never: in.Never})
	for _, i := range l[:min(len(l), 15)] {
		o.Items = append(o.Items, item{Title: i.Title, Kind: i.Kind, By: i.By, URL: i.URL, First: i.Lede})
	}
	if err == nil && len(l) == 0 {
		o.Say = "It answers, but it brought nothing in the last weeks."
	}
	return nil, o, err
}

type addSourceIn struct {
	Kind  string `json:"kind" jsonschema:"as find_sources gives it"`
	URL   string `json:"url" jsonschema:"as find_sources gives it"`
	Title string `json:"title" jsonschema:"what to call it"`
	Topic string `json:"topic" jsonschema:"the topic's id or name"`
	Must  string `json:"must,omitempty" jsonschema:"a pattern a title has to match, such as kernel|driver"`
	Never string `json:"never,omitempty" jsonschema:"a pattern no title may match"`
}
type sourceOut struct {
	said
	Source hub.SourceView `json:"source"`
}

func (s server) addSource(ctx context.Context, req *mcp.CallToolRequest, in addSourceIn) (*mcp.CallToolResult, sourceOut, error) {
	if err := s.mayChange(); err != nil {
		return nil, sourceOut{}, err
	}
	say, v, id, err := s.AddSource(ctx, who(req), store.Source{Kind: in.Kind, URL: in.URL, Title: in.Title, Topic: in.Topic, Must: in.Must, Never: in.Never})
	return nil, sourceOut{said{say, id}, v}, err
}

type changeSourceIn struct {
	ID    int64  `json:"id" jsonschema:"the source's number, from the list of sources"`
	Do    string `json:"do" jsonschema:"pause, resume or filter"`
	Must  string `json:"must,omitempty" jsonschema:"for filter: the pattern a title has to match"`
	Never string `json:"never,omitempty" jsonschema:"for filter: the pattern no title may match"`
}

func (s server) changeSource(ctx context.Context, req *mcp.CallToolRequest, in changeSourceIn) (*mcp.CallToolResult, sourceOut, error) {
	if err := s.mayChange(); err != nil {
		return nil, sourceOut{}, err
	}
	say, v, id, err := s.ChangeSource(ctx, who(req), in.ID, in.Do, in.Must, in.Never)
	return nil, sourceOut{said{say, id}, v}, err
}

type topicIn struct {
	Name    string `json:"name"`
	About   string `json:"about" jsonschema:"what belongs in it, in one sentence"`
	Because string `json:"because,omitempty" jsonschema:"what the owner likes that led here"`
}
type topicOut struct {
	said
	ID string `json:"id"`
}

func (s server) addTopic(ctx context.Context, req *mcp.CallToolRequest, in topicIn) (*mcp.CallToolResult, topicOut, error) {
	if err := s.mayChange(); err != nil {
		return nil, topicOut{}, err
	}
	t, id, err := s.TryTopic(ctx, who(req), in.Name, in.About, in.Because)
	return nil, topicOut{said{"Made the topic " + t.Name, id}, t.ID}, err
}

type changeTopicIn struct {
	Topic string `json:"topic" jsonschema:"the topic's id or name"`
	Do    string `json:"do" jsonschema:"more, less, stop or start"`
}

func (s server) changeTopic(ctx context.Context, req *mcp.CallToolRequest, in changeTopicIn) (*mcp.CallToolResult, said, error) {
	if err := s.mayChange(); err != nil {
		return nil, said{}, err
	}
	say, id, err := s.TurnTopic(ctx, who(req), in.Topic, in.Do)
	return nil, said{say, id}, err
}

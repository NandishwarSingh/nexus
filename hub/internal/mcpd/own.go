package mcpd

import (
	"cmp"
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/NandishwarSingh/nexus/hub/internal/hub"
)

func (s server) ownTools(m *mcp.Server) {
	mcp.AddTool(m, &mcp.Tool{Name: "status", Annotations: readOnly, Description: "How the hub is doing: space, what's broken, what it did last night, the ad blocker, the lock."}, s.status)
	mcp.AddTool(m, &mcp.Tool{Name: "taste", Annotations: readOnly, Description: "What the owner likes as numbers: topics, makers and kinds. 1 is as much as anything else, 3 is the most."}, s.taste)
	mcp.AddTool(m, &mcp.Tool{Name: "my_items", Annotations: readOnly, Description: "What the owner liked, saved, opened, finished or skipped, the newest first."}, s.mine)
	mcp.AddTool(m, &mcp.Tool{Name: "my_notes", Annotations: readOnly, Description: "What the owner wrote under items."}, s.notes)
	mcp.AddTool(m, &mcp.Tool{Name: "changes", Annotations: readOnly, Description: "What assistants changed here, the newest first, with the number of each change."}, s.changed)
	mcp.AddTool(m, &mcp.Tool{Name: "undo_change", Annotations: changes, Description: "Put one change by an assistant back the way it was."}, s.undo)
}

type statusOut struct {
	hub.Status
	LockOpen bool `json:"open" jsonschema:"whether files, chats and likes can be read now"`
}

func (s server) status(ctx context.Context, _ *mcp.CallToolRequest, _ none) (*mcp.CallToolResult, statusOut, error) {
	return nil, statusOut{s.Status(ctx), s.Vault.State().Open}, nil
}

type tasteOut struct {
	Topics []hub.Score `json:"topics"`
	Makers []hub.Score `json:"makers"`
	Kinds  []hub.Score `json:"kinds"`
}

func (s server) taste(ctx context.Context, req *mcp.CallToolRequest, _ none) (*mcp.CallToolResult, tasteOut, error) {
	o := tasteOut{[]hub.Score{}, []hub.Score{}, []hub.Score{}}
	if err := s.mayAskAbout(); err != nil {
		return nil, o, err
	}
	t, m, k, err := s.Taste(ctx)
	if err != nil {
		return nil, o, err
	}
	return nil, tasteOut{t, m, k}, s.note(req, "taste", "what you like, as numbers", "")
}

type mineIn struct {
	What  string `json:"what" jsonschema:"liked, saved, opened, finished or skipped"`
	At    int    `json:"at,omitempty" jsonschema:"the number to start at"`
	Count int    `json:"count,omitempty" jsonschema:"how many, 30 when left out and 100 at most"`
}
type mineOut struct {
	Items []mineItem `json:"items"`
}
type mineItem struct {
	item
	When string `json:"when"`
}

func (s server) mine(ctx context.Context, req *mcp.CallToolRequest, in mineIn) (*mcp.CallToolResult, mineOut, error) {
	o := mineOut{[]mineItem{}}
	if err := s.mayAskAbout(); err != nil {
		return nil, o, err
	}
	l, when, err := s.Mine(ctx, in.What, in.At, cmp.Or(in.Count, 30))
	if err != nil {
		return nil, o, err
	}
	for k, x := range short(l) {
		o.Items = append(o.Items, mineItem{x, when[k]})
	}
	return nil, o, s.note(req, "my_items", "what you "+in.What, "")
}

type pageOf struct {
	At    int `json:"at,omitempty" jsonschema:"the number to start at"`
	Count int `json:"count,omitempty" jsonschema:"how many, 30 when left out and 100 at most"`
}
type notesOut struct {
	Notes []hub.OwnNote `json:"notes"`
}

func (s server) notes(ctx context.Context, req *mcp.CallToolRequest, in pageOf) (*mcp.CallToolResult, notesOut, error) {
	if err := s.mayAskAbout(); err != nil {
		return nil, notesOut{[]hub.OwnNote{}}, err
	}
	l, err := s.OwnNotes(ctx, in.At, cmp.Or(in.Count, 30))
	if err != nil {
		return nil, notesOut{[]hub.OwnNote{}}, err
	}
	return nil, notesOut{l}, s.note(req, "my_notes", "your notes", "")
}

type changedOut struct {
	Changes []hub.Change `json:"changes"`
}

func (s server) changed(ctx context.Context, _ *mcp.CallToolRequest, in countIn) (*mcp.CallToolResult, changedOut, error) {
	l, err := s.Changes(ctx, min(max(cmp.Or(in.Count, 20), 1), 50))
	return nil, changedOut{l}, err
}

type undoIn struct {
	Change int64 `json:"change" jsonschema:"the number of the change"`
}

func (s server) undo(ctx context.Context, _ *mcp.CallToolRequest, in undoIn) (*mcp.CallToolResult, said, error) {
	if err := s.mayChange(); err != nil {
		return nil, said{}, err
	}
	return nil, said{Say: "It's back the way it was."}, s.Undo(ctx, in.Change)
}

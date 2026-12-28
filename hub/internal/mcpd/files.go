package mcpd

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/NandishwarSingh/nexus/hub/internal/library"
)

func (s server) fileTools(m *mcp.Server) {
	mcp.AddTool(m, &mcp.Tool{Name: "library", Annotations: readOnly, Description: "The owner's own films, series and albums."}, s.library)
	mcp.AddTool(m, &mcp.Tool{Name: "change_work", Annotations: changes, Description: "Set right what the library calls a film, series or album: its name, maker, year or kind."}, s.changeWork)
	mcp.AddTool(m, &mcp.Tool{Name: "list_files", Annotations: readOnly, Description: "The owner's documents, chats and photos. Works while the vault is open."}, s.files)
	mcp.AddTool(m, &mcp.Tool{Name: "search_files", Annotations: readOnly, Description: "Search inside the owner's documents and chats by words, person and day, in any mix. Gives the page or message each hit is on."}, s.find)
	mcp.AddTool(m, &mcp.Tool{Name: "read_file", Annotations: readOnly, Description: "Read pages of a document or messages of a chat, from a place on. Ask again with the next number for more."}, s.file)
	mcp.AddTool(m, &mcp.Tool{Name: "save_note", Annotations: changes, Description: "Keep something you wrote, such as a summary, among the owner's files. Markdown works."}, s.saveNote)
}

type workOut struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Kind  string   `json:"kind"`
	By    string   `json:"by,omitempty"`
	Year  int      `json:"year,omitempty"`
	Parts []string `json:"parts"`
}
type libraryOut struct {
	Works []workOut `json:"works"`
}

func (s server) library(ctx context.Context, _ *mcp.CallToolRequest, _ none) (*mcp.CallToolResult, libraryOut, error) {
	l, err := s.Lib.Works(ctx, false)
	o := libraryOut{Works: []workOut{}}
	for _, w := range l {
		x := workOut{ID: w.ID, Title: w.Title, Kind: w.Kind, By: w.By, Year: w.Year, Parts: []string{}}
		for _, p := range w.Parts {
			t := p.Title
			if w.Kind == "series" {
				t = fmt.Sprintf("S%d E%d %s", p.Season, p.Episode, p.Title)
			}
			x.Parts = append(x.Parts, t+" [lib-"+p.ID+"]")
		}
		o.Works = append(o.Works, x)
	}
	return nil, o, err
}

type changeWorkIn struct {
	ID    string `json:"id" jsonschema:"the work's id, from the library"`
	Title string `json:"title,omitempty"`
	By    string `json:"by,omitempty" jsonschema:"who made it"`
	Kind  string `json:"kind,omitempty" jsonschema:"film, series or album"`
	Year  int    `json:"year,omitempty"`
}

func (s server) changeWork(ctx context.Context, req *mcp.CallToolRequest, in changeWorkIn) (*mcp.CallToolResult, said, error) {
	if err := s.mayChange(); err != nil {
		return nil, said{}, err
	}
	say, id, err := s.NameWork(ctx, who(req), in.ID, in.Title, in.By, in.Kind, in.Year)
	return nil, said{say, id}, err
}

type findIn struct {
	Query string `json:"query,omitempty" jsonschema:"words to look for; leave out to list by person and day"`
	File  string `json:"file,omitempty" jsonschema:"a file's id, to look only in that one"`
	Who   string `json:"who,omitempty" jsonschema:"who wrote the message, or whose chat it is"`
	Since string `json:"since,omitempty" jsonschema:"the first day, as 2026-12-31"`
	Until string `json:"until,omitempty" jsonschema:"the last day, as 2026-12-31"`
	At    int    `json:"at,omitempty" jsonschema:"the number to start at"`
	Count int    `json:"count,omitempty" jsonschema:"how many, 20 when left out and 100 at most"`
}
type findOut struct {
	Hits  []library.Hit `json:"hits"`
	Total int           `json:"total"`
	Next  int           `json:"next,omitempty"`
}

func (s server) find(_ context.Context, req *mcp.CallToolRequest, in findIn) (*mcp.CallToolResult, findOut, error) {
	none := findOut{Hits: []library.Hit{}}
	if err := s.allowed(); err != nil {
		return nil, none, err
	}
	since, until, err := days(in.Since, in.Until)
	if err != nil {
		return nil, none, err
	}
	if in.Query == "" && in.File == "" && in.Who == "" && in.Since == "" && in.Until == "" {
		return nil, none, errors.New("say what to look for: words, a person, a file or a day")
	}
	a := library.Asked{Text: in.Query, Doc: in.File, Who: strings.TrimSpace(in.Who), Open: true, At: in.At, N: cmp.Or(in.Count, 20)}
	if !since.IsZero() {
		a.Since = since.Unix()
	}
	if !until.IsZero() {
		a.Until = until.Unix()
	}
	l, total, err := s.Lib.Messages(a)
	if err != nil {
		return nil, none, err
	}
	for k := range l {
		l[k].Snip = strings.NewReplacer("\x01", "", "\x02", "").Replace(l[k].Snip)
	}
	o := findOut{Hits: l, Total: total}
	if next := max(in.At, 0) + len(l); next < total {
		o.Next = next
	}
	asked := strings.Join(strings.Fields(strings.Join([]string{in.Query, in.Who, in.Since, in.Until}, " ")), " ")
	return nil, o, s.note(req, "search_files", asked, in.File)
}

type noteIn struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}
type noteOut struct {
	said
	ID string `json:"id" jsonschema:"the new file's id"`
}

func (s server) saveNote(ctx context.Context, req *mcp.CallToolRequest, in noteIn) (*mcp.CallToolResult, noteOut, error) {
	if err := s.mayChange(); err != nil {
		return nil, noteOut{}, err
	}
	if err := s.allowed(); err != nil {
		return nil, noteOut{}, err
	}
	doc, id, err := s.SaveText(ctx, who(req), in.Title, in.Text)
	if err != nil {
		return nil, noteOut{}, err
	}
	say := "Saved it among the files."
	if id == 0 {
		say = "The same text was there already."
	}
	return nil, noteOut{said{say, id}, doc}, nil
}

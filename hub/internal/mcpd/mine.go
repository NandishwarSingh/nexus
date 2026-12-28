package mcpd

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"os"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/NandishwarSingh/nexus/hub/internal/fetch"
	"github.com/NandishwarSingh/nexus/hub/internal/hub"
)

func (s server) mineTools(m *mcp.Server) {
	mcp.AddTool(m, &mcp.Tool{Name: "bookmarks", Annotations: readOnly, Description: "The owner's saved web pages, newest first or best match for the words. Narrow by folder, or ask again from a number for more."}, s.bookmarks)
	mcp.AddTool(m, &mcp.Tool{Name: "read_bookmark", Annotations: readOnly, Description: "One saved web page with its text."}, s.readBookmark)
	mcp.AddTool(m, &mcp.Tool{Name: "save_bookmark", Annotations: changes, Description: "Save a web page among the owner's bookmarks, with a title, a folder and a note. Use it when the owner asks to keep a page."}, s.saveBookmark)
	mcp.AddTool(m, &mcp.Tool{Name: "playlists", Annotations: readOnly, Description: "The owner's playlists, with how many songs each has and how long it is."}, s.playlists)
	mcp.AddTool(m, &mcp.Tool{Name: "read_playlist", Annotations: readOnly, Description: "One playlist with its songs in order."}, s.readPlaylist)
	mcp.AddTool(m, &mcp.Tool{Name: "make_playlist", Annotations: changes, Description: "Make a new playlist from songs, with a name and a short description. Use it when the owner wants a new list."}, s.makePlaylist)
	mcp.AddTool(m, &mcp.Tool{Name: "change_playlist", Annotations: changes, Description: "Rename a playlist, add or take songs, or put its songs in a new order. It can be undone and never removes the playlist itself."}, s.changePlaylist)
	mcp.AddTool(m, &mcp.Tool{Name: "goals", Annotations: readOnly, Description: "The owner's goals, whether goal mode is on, and how many things in the feed help with each."}, s.goals)
	mcp.AddTool(m, &mcp.Tool{Name: "set_goal", Annotations: changes, Description: "Add a goal the owner wants to get done, in their words. Use it only when the owner says what they want to get done."}, s.setGoal)
	mcp.AddTool(m, &mcp.Tool{Name: "rest_goal", Annotations: changes, Description: "Rest a goal for now, or wake one that was resting. It can be undone."}, s.restGoal)
	mcp.AddTool(m, &mcp.Tool{Name: "search_elsewhere", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &yes}, Description: "Search one other place right now for something the feed may not have. Use add_page with a result's web address to bring it in."}, s.searchElsewhere)
}

// personalRead checks the lock and the switches for the owner's own things.
func (s server) personalRead() error {
	if err := s.mayAskAbout(); err != nil {
		return err
	}
	return s.allowed()
}

// personalChange checks everything a change to the owner's own things needs.
func (s server) personalChange() error {
	if err := s.mayChange(); err != nil {
		return err
	}
	if err := s.mayAskAbout(); err != nil {
		return err
	}
	return s.allowed()
}

type bookmarksIn struct {
	Q      string `json:"q,omitempty" jsonschema:"words to look for in titles, sites, folders, notes and text"`
	Folder string `json:"folder,omitempty" jsonschema:"only the bookmarks in this folder"`
	At     int    `json:"at,omitempty" jsonschema:"the number to start at"`
	N      int    `json:"n,omitempty" jsonschema:"how many, 20 when left out and 50 at most"`
}
type bookmarksOut struct {
	Items   []hub.Bookmark `json:"items"`
	Folders map[string]int `json:"folders"`
	Total   int            `json:"total"`
	Next    int            `json:"next,omitempty"`
}

func (s server) bookmarks(ctx context.Context, req *mcp.CallToolRequest, in bookmarksIn) (*mcp.CallToolResult, bookmarksOut, error) {
	o := bookmarksOut{Items: []hub.Bookmark{}, Folders: map[string]int{}}
	if err := s.personalRead(); err != nil {
		return nil, o, err
	}
	n := min(max(cmp.Or(in.N, 20), 1), 50)
	l, folders, total, err := s.Bookmarks(ctx, in.Q, in.Folder, in.At, n, false)
	if err != nil {
		return nil, o, err
	}
	o.Items, o.Folders, o.Total = l, folders, total
	if next := max(in.At, 0) + len(l); next < total {
		o.Next = next
	}
	asked := strings.TrimSpace(strings.Join([]string{in.Q, in.Folder}, " "))
	if asked == "" {
		asked = "your bookmarks"
	}
	return nil, o, s.note(req, "bookmarks", asked, "")
}

type bookmarkIn struct {
	ID string `json:"id" jsonschema:"the bookmark's id"`
}
type bookmarkOut struct {
	hub.Bookmark
	Text string `json:"text"`
}

func (s server) readBookmark(ctx context.Context, req *mcp.CallToolRequest, in bookmarkIn) (*mcp.CallToolResult, bookmarkOut, error) {
	if err := s.personalRead(); err != nil {
		return nil, bookmarkOut{}, err
	}
	b, text, err := s.ReadBookmark(ctx, in.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, bookmarkOut{}, errors.New("no bookmark with that id")
	}
	if err != nil {
		return nil, bookmarkOut{}, err
	}
	if len([]rune(text)) > most {
		text = fetch.Cut(text, most-4)
	}
	return nil, bookmarkOut{Bookmark: b, Text: text}, s.note(req, "read_bookmark", b.Title, b.ID)
}

type saveBookmarkIn struct {
	URL    string `json:"url"`
	Title  string `json:"title,omitempty"`
	Folder string `json:"folder,omitempty"`
	Note   string `json:"note,omitempty"`
}
type bookmarkSavedOut struct {
	said
	Bookmark hub.Bookmark `json:"bookmark"`
}

func (s server) saveBookmark(ctx context.Context, req *mcp.CallToolRequest, in saveBookmarkIn) (*mcp.CallToolResult, bookmarkSavedOut, error) {
	if err := s.personalChange(); err != nil {
		return nil, bookmarkSavedOut{}, err
	}
	b, _, say, c, err := s.SaveBookmarkChange(ctx, who(req), in.URL, in.Title, in.Folder, in.Note)
	if err != nil {
		return nil, bookmarkSavedOut{}, err
	}
	return nil, bookmarkSavedOut{said{say, c}, b}, nil
}

type playlistsOut struct {
	Playlists []hub.Playlist `json:"playlists"`
}

func (s server) playlists(ctx context.Context, req *mcp.CallToolRequest, _ none) (*mcp.CallToolResult, playlistsOut, error) {
	o := playlistsOut{[]hub.Playlist{}}
	if err := s.personalRead(); err != nil {
		return nil, o, err
	}
	l, err := s.Playlists(ctx, "")
	if err != nil {
		return nil, o, err
	}
	o.Playlists = l
	return nil, o, s.note(req, "playlists", "your playlists", "")
}

func (s server) readPlaylist(ctx context.Context, req *mcp.CallToolRequest, in bookmarkIn) (*mcp.CallToolResult, hub.Playlist, error) {
	if err := s.personalRead(); err != nil {
		return nil, hub.Playlist{}, err
	}
	p, err := s.ReadPlaylist(ctx, in.ID)
	if errors.Is(err, os.ErrNotExist) {
		return nil, hub.Playlist{}, errors.New("no playlist with that id, or the owner removed it")
	}
	if err != nil {
		return nil, hub.Playlist{}, err
	}
	return nil, p, s.note(req, "read_playlist", p.Name, p.ID)
}

type makePlaylistIn struct {
	Name  string   `json:"name" jsonschema:"the playlist's name, 1 to 80 letters"`
	About string   `json:"about,omitempty" jsonschema:"a short description of the playlist"`
	Songs []string `json:"songs" jsonschema:"the ids of the songs, in order"`
}
type playlistOut struct {
	said
	Playlist hub.Playlist `json:"playlist"`
}

func (s server) makePlaylist(ctx context.Context, req *mcp.CallToolRequest, in makePlaylistIn) (*mcp.CallToolResult, playlistOut, error) {
	if err := s.personalChange(); err != nil {
		return nil, playlistOut{}, err
	}
	p, say, c, err := s.MakePlaylistChange(ctx, who(req), in.Name, in.About, in.Songs)
	if err != nil {
		return nil, playlistOut{}, err
	}
	return nil, playlistOut{said{say, c}, p}, nil
}

type changePlaylistIn struct {
	ID    string   `json:"id" jsonschema:"the playlist's id"`
	Name  string   `json:"name,omitempty" jsonschema:"the new name"`
	Add   []string `json:"add,omitempty" jsonschema:"song ids to add at the end"`
	Take  []string `json:"take,omitempty" jsonschema:"song ids to take out"`
	Order []string `json:"order,omitempty" jsonschema:"every song's id in the order wanted"`
}

func (s server) changePlaylist(ctx context.Context, req *mcp.CallToolRequest, in changePlaylistIn) (*mcp.CallToolResult, playlistOut, error) {
	if err := s.personalChange(); err != nil {
		return nil, playlistOut{}, err
	}
	p, say, c, err := s.ChangePlaylistChange(ctx, who(req), in.ID, in.Name, in.Add, in.Take, in.Order)
	if errors.Is(err, os.ErrNotExist) {
		return nil, playlistOut{}, errors.New("no playlist with that id, or the owner removed it")
	}
	if err != nil {
		return nil, playlistOut{}, err
	}
	return nil, playlistOut{said{say, c}, p}, nil
}

type goalsOut struct {
	Goals []hub.Aim `json:"goals"`
	On    bool      `json:"goal_mode"`
}

func (s server) goals(ctx context.Context, req *mcp.CallToolRequest, _ none) (*mcp.CallToolResult, goalsOut, error) {
	o := goalsOut{Goals: []hub.Aim{}}
	if err := s.personalRead(); err != nil {
		return nil, o, err
	}
	l, err := s.Aims(ctx)
	if err != nil {
		return nil, o, err
	}
	o.Goals, o.On = l, s.Pref("aims") == "on"
	return nil, o, s.note(req, "goals", "your goals and goal mode", "")
}

type setGoalIn struct {
	What string `json:"what" jsonschema:"what the owner wants to get done, in their words"`
}
type goalOut struct {
	said
	Goal hub.Aim `json:"goal"`
}

func (s server) setGoal(ctx context.Context, req *mcp.CallToolRequest, in setGoalIn) (*mcp.CallToolResult, goalOut, error) {
	if err := s.personalChange(); err != nil {
		return nil, goalOut{}, err
	}
	id, say, c, err := s.SetGoalChange(ctx, who(req), in.What)
	if err != nil {
		return nil, goalOut{}, err
	}
	return nil, goalOut{said{say, c}, hub.Aim{ID: id, What: strings.Join(strings.Fields(in.What), " ")}}, nil
}

type restGoalIn struct {
	ID      int64 `json:"id" jsonschema:"the goal's number, from goals"`
	Resting bool  `json:"resting" jsonschema:"true to rest it, false to wake it"`
}

func (s server) restGoal(ctx context.Context, req *mcp.CallToolRequest, in restGoalIn) (*mcp.CallToolResult, said, error) {
	if err := s.personalChange(); err != nil {
		return nil, said{}, err
	}
	say, c, err := s.RestGoalChange(ctx, who(req), in.ID, in.Resting)
	return nil, said{say, c}, err
}

type elsewhereIn struct {
	Q     string `json:"q" jsonschema:"what to search for"`
	Place string `json:"place" jsonschema:"one of the places: youtube, songs, podcasts, hackernews, github, wikipedia, papers, archive or pictures"`
}
type elsewhereItem struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	By     string `json:"by"`
	URL    string `json:"url"`
	Date   string `json:"date"`
	InFeed bool   `json:"in_feed"`
	Show   bool   `json:"show,omitempty"`
}
type elsewhereOut struct {
	Items []elsewhereItem `json:"items"`
}

func (s server) searchElsewhere(ctx context.Context, _ *mcp.CallToolRequest, in elsewhereIn) (*mcp.CallToolResult, elsewhereOut, error) {
	o := elsewhereOut{[]elsewhereItem{}}
	q := strings.TrimSpace(in.Q)
	if q == "" || len([]rune(q)) > 200 {
		return nil, o, errors.New("search for something, up to 200 letters")
	}
	if !slices.ContainsFunc(fetch.Places, func(p fetch.Place) bool { return p.ID == in.Place }) {
		return nil, o, errors.New("there's no such place to search")
	}
	if s.Fetch == nil {
		return nil, o, errors.New("the hub can't search other places right now")
	}
	l, err := s.Find(ctx, in.Place, q)
	if err != nil {
		return nil, o, err
	}
	for _, f := range l {
		o.Items = append(o.Items, elsewhereItem{ID: f.ID, Kind: f.Kind, Title: f.Title, By: f.By, URL: f.URL, Date: f.Date, InFeed: f.Here, Show: f.Show})
	}
	return nil, o, nil
}

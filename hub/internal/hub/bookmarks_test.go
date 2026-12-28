package hub_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
	"unicode/utf8"

	"github.com/NandishwarSingh/nexus/hub/internal/hub"
	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
	"github.com/NandishwarSingh/nexus/hub/internal/vault"
)

func dec(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("bad json %q: %v", s, err)
	}
	return m
}

func (s *site) bookmarks() []hub.Bookmark {
	s.t.Helper()
	l, _, _, err := s.hub.Bookmarks(context.Background(), "", "", 0, 100, false)
	if err != nil {
		s.t.Fatal(err)
	}
	return l
}

func TestBookmarksSaveTwiceRemoveAndRestore(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	raw := "  https://www.Example.com/a?utm_source=x#top  "
	b, fresh, err := s.hub.SaveBookmark(ctx, raw, "", "", "")
	if err != nil || !fresh {
		t.Fatalf("first save: %+v %v %v", b, fresh, err)
	}
	if b.URL != strings.TrimSpace(raw) {
		t.Fatalf("url changed: %q", b.URL)
	}
	if b.Title != "example.com" || b.Site != "example.com" {
		t.Fatalf("title didn't fall back to the site: %+v", b)
	}
	if b.ID != store.ID(store.Canonical(b.URL)) {
		t.Fatalf("id isn't the canonical id: %q", b.ID)
	}

	b2, fresh, err := s.hub.SaveBookmark(ctx, "https://example.com/a", "A title", "Reading", "keep this")
	if err != nil || fresh {
		t.Fatalf("second save: %+v %v %v", b2, fresh, err)
	}
	if b2.ID != b.ID || b2.Folder != "Reading" || b2.Note != "keep this" {
		t.Fatalf("filling empty fields failed: %+v", b2)
	}
	if b2.Title != "A title" {
		t.Fatalf("title wasn't filled from the site placeholder: %+v", b2)
	}

	b3, fresh, err := s.hub.SaveBookmark(ctx, b.URL, "", "", "")
	if err != nil || fresh {
		t.Fatalf("third save: %+v %v %v", b3, fresh, err)
	}
	if b3.Title != "A title" || b3.Folder != "Reading" || b3.Note != "keep this" {
		t.Fatalf("a filled field was overwritten: %+v", b3)
	}

	if err := s.hub.RemoveBookmark(ctx, b.ID, true); err != nil {
		t.Fatal(err)
	}
	if l := s.bookmarks(); len(l) != 0 {
		t.Fatalf("removed bookmark still listed: %+v", l)
	}
	l, folders, total, err := s.hub.Bookmarks(ctx, "", "", 0, 10, true)
	if err != nil || len(l) != 1 || l[0].ID != b.ID || total != 1 {
		t.Fatalf("removed list: %+v %d %v", l, total, err)
	}
	if folders["Reading"] != 0 {
		t.Fatalf("folders counted a removed bookmark: %+v", folders)
	}

	if _, fresh, err = s.hub.SaveBookmark(ctx, b.URL, "", "", ""); err != nil || fresh {
		t.Fatalf("bringing back by saving again: %v %v", fresh, err)
	}
	if l := s.bookmarks(); len(l) != 1 || l[0].ID != b.ID {
		t.Fatalf("it didn't come back: %+v", l)
	}

	if err := s.hub.RemoveBookmark(ctx, b.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.hub.RemoveBookmark(ctx, b.ID, false); err != nil {
		t.Fatal(err)
	}
	if l := s.bookmarks(); len(l) != 1 {
		t.Fatalf("restore didn't bring it back: %+v", l)
	}
	if err := s.hub.RemoveBookmark(ctx, "nope", true); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("unknown remove: %v", err)
	}
	if err := s.hub.RemoveBookmark(ctx, "nope", false); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("unknown restore: %v", err)
	}
	if _, _, err := s.hub.ReadBookmark(ctx, "nope"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("unknown read: %v", err)
	}
	title := "new"
	if err := s.hub.EditBookmark(ctx, b.ID, &title, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.hub.EditBookmark(ctx, "nope", &title, nil, nil); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("unknown edit: %v", err)
	}
}

func TestBookmarksFoldersLimitsAndPages(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	mk := func(u, title, folder, note string) hub.Bookmark {
		t.Helper()
		b, _, err := s.hub.SaveBookmark(ctx, u, title, folder, note)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	a := mk("https://example.com/1", "One", "Reading", "")
	b := mk("https://example.com/2", "Two", "Reading", "")
	c := mk("https://example.com/3", "Three", "Work", "")
	d := mk("https://example.com/4", "Four", "", "")
	e := mk("http://example.com/5", "Five", "", "")
	// Set dates apart so newest first is clear.
	times := map[string]int64{a.ID: 100, b.ID: 200, c.ID: 300, d.ID: 400, e.ID: 50}
	if err := s.hub.Vault.With(func(db *sql.DB) error {
		for id, at := range times {
			if _, err := db.Exec(`UPDATE bookmarks SET at = ? WHERE id = ?`, at, id); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.hub.SaveBookmark(ctx, "javascript:alert(1)", "x", "", ""); err == nil {
		t.Fatal("javascript saved")
	}
	for _, raw := range []string{"", "   ", "not a url", "ftp://example.com/x", "http://", "https://" + strings.Repeat("a", 4000)} {
		if _, _, err := s.hub.SaveBookmark(ctx, raw, "", "", ""); err == nil {
			t.Errorf("bad address accepted: %.20q", raw)
		}
	}
	for _, c := range []struct{ name, title, folder, note string }{
		{"title too long", strings.Repeat("é", 301), "", ""},
		{"folder too long", "", strings.Repeat("f", 81), ""},
		{"note too long", "", "", strings.Repeat("n", 4001)},
	} {
		if _, _, err := s.hub.SaveBookmark(ctx, "https://example.com/too-long-"+c.name, c.title, c.folder, c.note); err == nil {
			t.Errorf("%s accepted", c.name)
		}
	}
	edge, _, err := s.hub.SaveBookmark(ctx, "https://example.com/edges", strings.Repeat("é", 300), strings.Repeat("f", 80), strings.Repeat("n", 4000))
	if err != nil || len([]rune(edge.Title)) != 300 || len([]rune(edge.Folder)) != 80 || len([]rune(edge.Note)) != 4000 {
		t.Fatalf("exact limits: %+v %v", edge, err)
	}
	if err := s.hub.RemoveBookmark(ctx, edge.ID, true); err != nil {
		t.Fatal(err)
	}

	if err := s.hub.RemoveBookmark(ctx, c.ID, true); err != nil {
		t.Fatal(err)
	}
	list, folders, total, err := s.hub.Bookmarks(ctx, "", "", -5, 1000, false)
	if err != nil {
		t.Fatal(err)
	}
	if total != 4 || len(list) != 4 || list == nil || folders == nil {
		t.Fatalf("list: %d %d %v %v", total, len(list), list, folders)
	}
	if list[0].ID != d.ID || list[1].ID != b.ID || list[2].ID != a.ID || list[3].ID != e.ID {
		t.Fatalf("not newest first: %+v", list)
	}
	if folders["Reading"] != 2 || folders["Work"] != 0 || folders[""] != 2 {
		t.Fatalf("folders: %+v", folders)
	}
	if l, _, total, err := s.hub.Bookmarks(ctx, "", "Reading", 0, 0, false); err != nil || total != 2 || len(l) != 1 {
		t.Fatalf("n clamp and folder filter: %d %d %v", total, len(l), err)
	}
	if l, _, _, err := s.hub.Bookmarks(ctx, "", "", 2, 2, false); err != nil || len(l) != 2 || l[0].ID != a.ID {
		t.Fatalf("offset: %+v %v", l, err)
	}
	if l, _, _, err := s.hub.Bookmarks(ctx, "no-such-word", "", 0, 10, false); err != nil || l == nil || len(l) != 0 {
		t.Fatalf("empty search isn't an empty list: %+v %v", l, err)
	}
}

func TestBookmarksSearchAndHindi(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	a, _, err := s.hub.SaveBookmark(ctx, "https://example.com/a", "Boats on the river", "Water", "sailing")
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := s.hub.SaveBookmark(ctx, "https://example.com/b", "A quiet morning", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.hub.Vault.With(func(db *sql.DB) error {
		if _, err := db.Exec(`UPDATE bookmarks SET note = 'a long text about boats', text = 'many words here about boats and rivers' WHERE id = ?`, a.ID); err != nil {
			return err
		}
		_, err := db.Exec(`UPDATE bookmarks SET text = 'यह एक किताब है और उसमें कहानियाँ हैं' WHERE id = ?`, b.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	list, folders, total, err := s.hub.Bookmarks(ctx, "river", "Water", 0, 10, false)
	if err != nil || total != 1 || len(list) != 1 || list[0].ID != a.ID {
		t.Fatalf("folder search: %+v %d %v", list, total, err)
	}
	if list[0].Snip == "" {
		t.Fatal("a search hit has no snip")
	}
	if list[0].Words != 7 {
		t.Fatalf("words: %d", list[0].Words)
	}
	list, _, total, err = s.hub.Bookmarks(ctx, "किताब", "", 0, 10, false)
	if err != nil || total != 1 || len(list) != 1 || list[0].ID != b.ID {
		t.Fatalf("Hindi search: %+v %d %v", list, total, err)
	}
	if len(folders) == 0 {
		t.Fatal("folders missing")
	}
	// The last word is a prefix, and a miss on all words falls back to the ones with most.
	if l, _, _, err := s.hub.Bookmarks(ctx, "bo", "", 0, 10, false); err != nil || len(l) != 1 || l[0].ID != a.ID {
		t.Fatalf("prefix search: %+v %v", l, err)
	}
	if l, _, _, err := s.hub.Bookmarks(ctx, "किता", "", 0, 10, false); err != nil || len(l) != 1 || l[0].ID != b.ID {
		t.Fatalf("Hindi prefix search: %+v %v", l, err)
	}
}

func TestBookmarksLockedEverywhere(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	b, _, err := s.hub.SaveBookmark(ctx, "https://example.com/locked", "Locked", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.hub.Vault.SetPassword(ctx, "a long password"); err != nil {
		t.Fatal(err)
	}
	if err := s.hub.Vault.Lock(); err != nil {
		t.Fatal(err)
	}
	check := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, vault.ErrLocked) {
			t.Errorf("%s: got %v, want locked", name, err)
		}
	}
	_, _, err = s.hub.SaveBookmark(ctx, "https://example.com/x", "", "", "")
	check("save", err)
	if _, _, _, err := s.hub.Bookmarks(ctx, "", "", 0, 10, false); !errors.Is(err, vault.ErrLocked) {
		check("list", err)
	}
	if _, _, err := s.hub.ReadBookmark(ctx, b.ID); !errors.Is(err, vault.ErrLocked) {
		check("read", err)
	}
	title := "x"
	check("edit", s.hub.EditBookmark(ctx, b.ID, &title, nil, nil))
	check("remove", s.hub.RemoveBookmark(ctx, b.ID, true))
	check("restore", s.hub.RemoveBookmark(ctx, b.ID, false))
	if _, err := s.hub.FetchBookmarks(ctx, 5); !errors.Is(err, vault.ErrLocked) {
		check("fetch", err)
	}
	if _, err := s.hub.ImportBookmarks(ctx, []hub.Bookmark{{URL: "https://example.com/y"}}); !errors.Is(err, vault.ErrLocked) {
		check("import", err)
	}

	html := []byte(`<!DOCTYPE NETSCAPE-Bookmark-file-1><DL><DT><A HREF="https://example.com/z">Z</A></DL>`)
	cases := []struct {
		name, method, path string
		body               any
	}{
		{"list", "GET", "/api/bookmarks", nil},
		{"save", "POST", "/api/bookmarks", map[string]string{"url": "https://example.com/x"}},
		{"read", "GET", "/api/bookmarks/" + b.ID, nil},
		{"edit", "PATCH", "/api/bookmarks/" + b.ID, map[string]string{"title": "x"}},
		{"remove", "DELETE", "/api/bookmarks/" + b.ID, nil},
		{"restore", "POST", "/api/bookmarks/" + b.ID + "/restore", nil},
		{"import", "POST", "/api/bookmarks/import", html},
		{"save without a body", "POST", "/api/bookmarks", nil},
		{"import without a file", "POST", "/api/bookmarks/import", []byte("{}")},
	}
	for _, c := range cases {
		if w := s.ask(c.method, c.path, c.body); w.Code != http.StatusLocked {
			t.Errorf("%s over HTTP got %d, want 423: %s", c.name, w.Code, w.Body)
		}
	}
}

func TestBookmarksVisitorGetsNothing(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	b, _, err := s.hub.SaveBookmark(ctx, "https://example.com/private", "Private", "Reading", "secret note")
	if err != nil {
		t.Fatal(err)
	}
	h := s.hub.Visitors().GuestHandler(host, fstest.MapFS{"index.html": {Data: []byte("<!doctype html><html lang=\"en\">app")}}, func() bool { return true })
	for _, p := range []string{"/api/bookmarks", "/api/bookmarks/" + b.ID, "/api/bookmarks/import"} {
		w := s.visit(h, "GET", p)
		if w.Code != http.StatusNotFound {
			t.Errorf("visitor got %d from GET %s: %s", w.Code, p, w.Body)
		}
		if strings.Contains(w.Body.String(), "secret note") || strings.Contains(w.Body.String(), "private") {
			t.Errorf("visitor saw bookmark data at %s: %s", p, w.Body)
		}
	}
	for _, x := range [][2]string{{"POST", "/api/bookmarks"}, {"DELETE", "/api/bookmarks/" + b.ID}, {"PATCH", "/api/bookmarks/" + b.ID}, {"POST", "/api/bookmarks/import"}, {"POST", "/api/bookmarks/" + b.ID + "/restore"}} {
		w := s.visit(h, x[0], x[1], "Tailscale-User-Login", owner)
		if w.Code == http.StatusOK {
			t.Errorf("visitor got 200 from %s %s", x[0], x[1])
		}
		if strings.Contains(w.Body.String(), "secret note") || strings.Contains(w.Body.String(), "private") {
			t.Errorf("visitor saw bookmark data at %s: %s", x[1], w.Body)
		}
	}
}

const htmlBookmarks = `<!DOCTYPE NETSCAPE-Bookmark-file-1>
<META HTTP-EQUIV="Content-Type" CONTENT="text/html; charset=UTF-8">
<TITLE>Bookmarks</TITLE>
<H1>Bookmarks</H1>
<DL><p>
  <DT><H3 ADD_DATE="1600000000" PERSONAL_TOOLBAR_FOLDER="true">Bookmarks bar</H3>
  <DL><p>
    <DT><A HREF="https://example.com/a" ADD_DATE="1577934245">Fish &amp; Chips</A>
    <DT><H3 ADD_DATE="1600000000">Recipes</H3>
    <DL><p>
      <DT><H3>Dinner</H3>
      <DL><p>
        <DT><A HREF="https://example.com/b" ADD_DATE="1600000000">Soup</A>
      </DL><p>
    </DL><p>
    <DT><A HREF="javascript:alert(1)" ADD_DATE="1600000000">Bad</A>
    <DT><A HREF="data:text/html,hi">Data</A>
    <DT><A HREF="file:///etc/passwd">File</A>
    <DT><A HREF="chrome://settings">Chrome</A>
    <DT><A HREF="about:blank">About</A>
    <DT><A HREF="place:foo">Place</A>
  </DL><p>
  <DT><H3>Other bookmarks</H3>
  <DL><p>
    <DT><A HREF="https://example.com/c" ADD_DATE="1600000000">Loose</A>
  </DL><p>
</DL><p>`

func TestBookmarksParseHTML(t *testing.T) {
	l, err := hub.ParseBookmarks([]byte(htmlBookmarks))
	if err != nil {
		t.Fatal(err)
	}
	if len(l) != 3 {
		t.Fatalf("got %d: %+v", len(l), l)
	}
	want := []struct{ url, title, folder, at string }{
		{"https://example.com/a", "Fish & Chips", "", "2020-01-02T03:04:05Z"},
		{"https://example.com/b", "Soup", "Recipes / Dinner", "2020-09-13T12:26:40Z"},
		{"https://example.com/c", "Loose", "", "2020-09-13T12:26:40Z"},
	}
	for k, w := range want {
		got := l[k]
		if got.URL != w.url || got.Title != w.title || got.Folder != w.folder || got.At != w.at {
			t.Errorf("%d: got %+v, want %+v", k, got, w)
		}
		if got.ID != store.ID(store.Canonical(got.URL)) || got.State != "new" {
			t.Errorf("%d: bad id/state: %+v", k, got)
		}
	}
}

func chromeFixture(dateAdded string) string {
	return `{
		"roots": {
			"bookmark_bar": {
				"name": "Bookmarks bar", "type": "folder", "date_added": "0",
				"children": [
					{"name": "Alpha", "type": "url", "url": "https://example.com/alpha", "date_added": ` + dateAdded + `},
					{"name": "Folder", "type": "folder", "children": [
						{"name": "Beta", "type": "url", "url": "https://example.com/beta", "date_added": "13300000000000000"},
						{"name": "Bad", "type": "url", "url": "javascript:void(0)"}
					]}
				]
			},
			"other": {
				"name": "Other bookmarks", "type": "folder",
				"children": [{"name": "Gamma", "type": "url", "url": "https://example.com/gamma", "date_added": "13300000000000000"}]
			},
			"synced": {"name": "Mobile bookmarks", "type": "folder", "children": []}
		},
		"version": 1
	}`
}

func TestBookmarksParseChromeJSON(t *testing.T) {
	when := time.Date(2021, 5, 6, 7, 8, 9, 0, time.UTC)
	micros := (when.Unix() + 11644473600) * 1_000_000
	l, err := hub.ParseBookmarks([]byte(chromeFixture(`"` + strconv.FormatInt(micros, 10) + `"`)))
	if err != nil {
		t.Fatal(err)
	}
	if len(l) != 3 {
		t.Fatalf("got %d: %+v", len(l), l)
	}
	want := []struct{ url, title, folder, at string }{
		{"https://example.com/alpha", "Alpha", "", when.Format(time.RFC3339)},
		{"https://example.com/beta", "Beta", "Folder", "2022-06-18T04:26:40Z"},
		{"https://example.com/gamma", "Gamma", "", "2022-06-18T04:26:40Z"},
	}
	for k, w := range want {
		got := l[k]
		if got.URL != w.url || got.Title != w.title || got.Folder != w.folder || got.At != w.at {
			t.Errorf("%d: got %+v, want %+v", k, got, w)
		}
	}
	if _, err := hub.ParseBookmarks([]byte("not bookmarks")); err == nil {
		t.Fatal("garbage accepted")
	}
	// Nesting deeper than 50 is refused.
	deep := "<DL>"
	for range 51 {
		deep += "<DT><H3>f</H3><DL>"
	}
	deep += `<DT><A HREF="https://example.com/x">x</A>`
	for range 51 {
		deep += "</DL>"
	}
	if _, err := hub.ParseBookmarks([]byte(deep)); err == nil {
		t.Fatal("deep nesting accepted")
	}
	// Exactly 50 nested folders are kept, with the whole folder path.
	ok := "<DL>"
	var parts []string
	for i := range 50 {
		parts = append(parts, "f"+strconv.Itoa(i))
		ok += "<DT><H3>" + parts[len(parts)-1] + "</H3><DL>"
	}
	ok += `<DT><A HREF="https://example.com/x">x</A>`
	for range 51 {
		ok += "</DL>"
	}
	l, err = hub.ParseBookmarks([]byte(ok))
	if err != nil || len(l) != 1 || l[0].Folder != strings.Join(parts, " / ") {
		t.Fatalf("50 deep: %+v %v", l, err)
	}
}

func TestBookmarksImportAndRoutes(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	w := s.ask("POST", "/api/bookmarks/import", []byte(htmlBookmarks))
	out := dec(t, s.want(200, w))
	if out["added"] != float64(3) || out["found"] != float64(3) {
		t.Fatalf("import response: %v", out)
	}
	// Importing again adds nothing but finds the same three.
	out = dec(t, s.want(200, s.ask("POST", "/api/bookmarks/import", []byte(htmlBookmarks))))
	if out["added"] != float64(0) || out["found"] != float64(3) {
		t.Fatalf("second import: %v", out)
	}
	l, folders, total, err := s.hub.Bookmarks(ctx, "", "Recipes / Dinner", 0, 10, false)
	if err != nil || total != 1 || len(l) != 1 || l[0].Title != "Soup" || l[0].At != "2020-09-13T12:26:40Z" {
		t.Fatalf("imported folder/date: %+v %d %v", l, total, err)
	}
	if folders["Recipes / Dinner"] != 1 {
		t.Fatalf("folders: %+v", folders)
	}
	if _, err := s.hub.ImportBookmarks(ctx, []hub.Bookmark{{URL: "https://example.com/direct", Title: "Direct", At: "2019-02-03T04:05:06Z"}}); err != nil {
		t.Fatal(err)
	}
	if l, _, _, err := s.hub.Bookmarks(ctx, "", "", 0, 20, false); err != nil || len(l) < 4 {
		t.Fatalf("direct import: %+v %v", l, err)
	}

	// The rest of the routes.
	body := dec(t, s.want(200, s.ask("POST", "/api/bookmarks", map[string]string{"url": "https://example.com/route", "title": "Route", "folder": "R", "note": "N"})))
	item := body["item"].(map[string]any)
	id := item["id"].(string)
	if body["new"] != true {
		t.Fatalf("new flag: %v", body)
	}
	got := dec(t, s.want(200, s.ask("GET", "/api/bookmarks/"+id, nil)))
	if got["item"].(map[string]any)["title"] != "Route" || got["text"] != "" {
		t.Fatalf("read route: %v", got)
	}
	s.want(200, s.ask("PATCH", "/api/bookmarks/"+id, map[string]string{"folder": "R2"}))
	got = dec(t, s.want(200, s.ask("GET", "/api/bookmarks/"+id, nil)))
	if got["item"].(map[string]any)["folder"] != "R2" {
		t.Fatalf("patch route: %v", got)
	}
	list := dec(t, s.want(200, s.ask("GET", "/api/bookmarks?folder=R2&at=0&n=5", nil)))
	if list["total"] != float64(1) || len(list["items"].([]any)) != 1 {
		t.Fatalf("list route: %v", list)
	}
	s.want(200, s.ask("DELETE", "/api/bookmarks/"+id, nil))
	removed := dec(t, s.want(200, s.ask("GET", "/api/bookmarks?removed=1", nil)))
	if removed["total"] != float64(1) {
		t.Fatalf("removed route: %v", removed)
	}
	s.want(200, s.ask("POST", "/api/bookmarks/"+id+"/restore", nil))
	list = dec(t, s.want(200, s.ask("GET", "/api/bookmarks?q=Route", nil)))
	if list["total"] != float64(1) {
		t.Fatalf("restore route: %v", list)
	}
	s.want(400, s.ask("POST", "/api/bookmarks", map[string]string{"url": "javascript:alert(1)"}))
	s.want(404, s.ask("GET", "/api/bookmarks/nope", nil))
	s.want(404, s.ask("PATCH", "/api/bookmarks/nope", map[string]string{"title": "x"}))
	s.want(404, s.ask("DELETE", "/api/bookmarks/nope", nil))
	s.want(400, s.ask("POST", "/api/bookmarks/import", []byte("garbage")))
	if w := s.ask("POST", "/api/bookmarks", map[string]string{"url": "https://example.com/route2"}); w.Code != 200 {
		t.Fatalf("valid save via HTTP: %d %s", w.Code, w.Body)
	}
}

type fakeRT struct {
	mu    sync.Mutex
	calls []string
	body  string
	err   error
}

func (f *fakeRT) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.calls = append(f.calls, r.URL.String())
	f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	body := f.body
	if body == "" {
		body = `<html><head><title>Fetched Headline</title><meta property="og:image" content="https://read.example.com/pic.jpg"></head>
			<body><article><h1>Fetched Headline</h1><p>This is a story about a boat and the river it sailed on.</p></article></body></html>`
	}
	res := &http.Response{
		StatusCode: 200, Status: "200 OK", Request: r,
		Header:        http.Header{"Content-Type": {"text/html; charset=utf-8"}},
		Body:          io.NopCloser(strings.NewReader(body)),
		ContentLength: int64(len(body)),
	}
	return res, nil
}

func (f *fakeRT) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func useFake(t *testing.T, rt http.RoundTripper) {
	t.Helper()
	old := safehttp.Client
	safehttp.Client = &http.Client{Transport: rt}
	t.Cleanup(func() { safehttp.Client = old })
}

func TestBookmarksFetchSkipsPrivateHosts(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	rt := &fakeRT{}
	useFake(t, rt)
	hosts := []string{
		"http://127.0.0.1/a", "http://localhost/a", "http://box.local/a",
		"http://home.example.ts.net/a", "http://intranet/a", "http://[::1]/a",
		"http://192.168.1.50/a", "http://10.0.0.1/a",
	}
	for _, u := range hosts {
		if _, _, err := s.hub.SaveBookmark(ctx, u, "", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	n, err := s.hub.FetchBookmarks(ctx, 50)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 || rt.count() != 0 {
		t.Fatalf("private hosts were fetched: n=%d calls=%d", n, rt.count())
	}
	l := s.bookmarks()
	if len(l) != len(hosts) {
		t.Fatalf("got %d bookmarks", len(l))
	}
	for _, b := range l {
		got, text, err := s.hub.ReadBookmark(ctx, b.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.State != "read" || text != "" || got.Words != 0 {
			t.Errorf("%s: state %q, text %q, words %d", b.URL, got.State, text, got.Words)
		}
	}
}

func TestBookmarksFetchGivesUpAfterThreeFails(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	rt := &fakeRT{err: errors.New("site is off")}
	useFake(t, rt)
	b, _, err := s.hub.SaveBookmark(ctx, "https://one.example.invalid/page", "Title", "", "")
	if err != nil {
		t.Fatal(err)
	}
	for attempt := 1; attempt <= 3; attempt++ {
		n, err := s.hub.FetchBookmarks(ctx, 10)
		if err != nil {
			t.Fatal(err)
		}
		if n != 1 || rt.count() != attempt {
			t.Fatalf("attempt %d: n=%d calls=%d", attempt, n, rt.count())
		}
		got, _, err := s.hub.ReadBookmark(ctx, b.ID)
		if err != nil {
			t.Fatal(err)
		}
		var tries int
		if err := s.hub.Vault.With(func(db *sql.DB) error {
			return db.QueryRow(`SELECT tries FROM bookmarks WHERE id = ?`, b.ID).Scan(&tries)
		}); err != nil {
			t.Fatal(err)
		}
		if got.State != "failed" || tries != attempt {
			t.Fatalf("attempt %d: state %q tries %d", attempt, got.State, tries)
		}
	}
	n, err := s.hub.FetchBookmarks(ctx, 10)
	if err != nil || n != 0 || rt.count() != 3 {
		t.Fatalf("after three fails: n=%d calls=%d err=%v", n, rt.count(), err)
	}
}

func TestBookmarksFetchFillsTitleAndCutsText(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	rt := &fakeRT{}
	useFake(t, rt)
	one, _, err := s.hub.SaveBookmark(ctx, "https://read.example.com/story", "", "Reading", "note")
	if err != nil {
		t.Fatal(err)
	}
	two, _, err := s.hub.SaveBookmark(ctx, "https://two.example.com/story", "My own title", "", "")
	if err != nil {
		t.Fatal(err)
	}
	n, err := s.hub.FetchBookmarks(ctx, 10)
	if err != nil || n != 2 || rt.count() != 2 {
		t.Fatalf("fetch: n=%d calls=%d err=%v", n, rt.count(), err)
	}
	got, text, err := s.hub.ReadBookmark(ctx, one.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Fetched Headline" || got.Img != "https://read.example.com/pic.jpg" || got.State != "read" || got.Words == 0 || text == "" {
		t.Fatalf("filled page: %+v text=%q", got, text)
	}
	got2, _, err := s.hub.ReadBookmark(ctx, two.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got2.Title != "My own title" || got2.State != "read" {
		t.Fatalf("an existing title was overwritten: %+v", got2)
	}

	// Text longer than 200,000 bytes is cut without breaking a UTF-8 character.
	rt.body = `<html><head><title>Big</title></head><body><article><p>` + strings.Repeat("é ", 150000) + `</p></article></body></html>`
	big, _, err := s.hub.SaveBookmark(ctx, "https://big.example.com/page", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.hub.FetchBookmarks(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if _, text, err = s.hub.ReadBookmark(ctx, big.ID); err != nil {
		t.Fatal(err)
	}
	if len(text) == 0 || len(text) > 200_000 || !utf8.ValidString(text) {
		t.Fatalf("cut text: %d bytes, valid %v", len(text), utf8.ValidString(text))
	}
}

package mcpd_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

var readTools = []string{
	"home_feed", "search", "newest", "read_item", "similar", "turned_away",
	"map_view", "map_around", "map_routes", "map_groups", "map_hidden", "map_gaps",
	"sources", "find_sources", "test_source",
	"library", "list_files", "search_files", "read_file",
	"status", "taste", "my_items", "my_notes", "changes",
	"bookmarks", "read_bookmark", "playlists", "read_playlist", "goals", "search_elsewhere",
}

var changeTools = []string{
	"let_in", "throw_out", "add_page",
	"map_add", "map_change", "map_grow",
	"add_source", "change_source", "add_topic", "change_topic", "look_for",
	"change_work", "save_note",
	"save_bookmark", "make_playlist", "change_playlist", "set_goal", "rest_goal",
	"undo_change",
}

func TestToolsAreSafeAndAnnotated(t *testing.T) {
	s := open(t)
	tools := s.tools()
	if len(tools) == 0 {
		t.Fatal("no tools")
	}
	want := map[string]bool{}
	for _, name := range readTools {
		want[name] = true
	}
	for _, name := range changeTools {
		want[name] = false
	}
	seen := map[string]bool{}
	for _, x := range tools {
		if seen[x.Name] {
			t.Errorf("%q is listed twice", x.Name)
		}
		seen[x.Name] = true
		if strings.TrimSpace(x.Description) == "" {
			t.Errorf("%q has no description", x.Name)
		}
		text := strings.ToLower(x.Name + " " + x.Description)
		for _, bad := range []string{"delete", "unlock", "password"} {
			if strings.Contains(text, bad) {
				t.Errorf("%q offers %q: %s", x.Name, bad, x.Description)
			}
		}
		isRead, known := want[x.Name]
		if !known {
			t.Errorf("unexpected tool %q", x.Name)
			continue
		}
		readOnly := x.Annotations != nil && x.Annotations.ReadOnlyHint
		if readOnly != isRead {
			t.Errorf("%q read-only is %v, want %v", x.Name, readOnly, isRead)
		}
	}
	for name := range want {
		if !seen[name] {
			t.Errorf("%q is missing from the list", name)
		}
	}
}

type changeCall struct {
	name string
	args any
}

func changingCalls() []changeCall {
	return []changeCall{
		{"let_in", map[string]any{"id": "offer1"}},
		{"throw_out", map[string]any{"id": "story1", "why": "Spam and noise"}},
		{"add_page", map[string]any{"url": "made-up-page"}},
		{"map_add", map[string]any{"name": "New Thing", "kind": "Band", "about": "A made-up band", "links": []map[string]any{{"to": "Quiet Harbor", "how": "plays with", "source": "https://example.org/proof"}}}},
		{"map_change", map[string]any{"do": "remove_thing", "from": "Quiet Harbor"}},
		{"map_grow", map[string]any{"names": []string{}}},
		{"change_work", map[string]any{"id": "work1", "title": "New Film"}},
		{"save_note", map[string]any{"title": "A note", "text": "Some words."}},
		{"add_source", map[string]any{"kind": "nope", "url": "made-up", "title": "New Source", "topic": "boats"}},
		{"change_source", map[string]any{"id": 1, "do": "pause"}},
		{"add_topic", map[string]any{"name": "Fishing", "about": "Things about fishing and boats"}},
		{"change_topic", map[string]any{"topic": "boats", "do": "more"}},
		{"look_for", map[string]any{"name": "Quiet Harbor"}},
		{"undo_change", map[string]any{"change": 1}},
	}
}

func TestLockedVaultRefusesChanges(t *testing.T) {
	s := open(t)
	s.fixture()
	s.lock()
	before := s.state()

	for _, c := range changingCalls() {
		t.Run(c.name, func(t *testing.T) {
			_, text, failed := s.call(c.name, c.args)
			if !failed {
				t.Errorf("%s changed something while the vault was locked: %s", c.name, text)
			} else if !strings.Contains(text, "vault is locked") {
				t.Errorf("%s failed for the wrong reason: %s", c.name, text)
			}
		})
	}
	if after := s.state(); after != before {
		t.Fatalf("rows changed while the vault was locked:\n%s\nbefore:\n%s", after, before)
	}

	for _, c := range []struct {
		name string
		args any
	}{
		{"home_feed", map[string]any{}},
		{"map_view", map[string]any{}},
	} {
		t.Run("read "+c.name, func(t *testing.T) {
			res, text, failed := s.call(c.name, c.args)
			if failed {
				t.Fatalf("%s failed while locked: %s", c.name, text)
			}
			out := decodeOut[map[string]any](t, res)
			if len(out) == 0 {
				t.Fatalf("%s returned nothing", c.name)
			}
		})
	}
}

func TestChangesTurnedOffRefusesChanges(t *testing.T) {
	s := open(t)
	s.fixture()
	s.setPref("mcp-change", "off")
	before := s.state()

	for _, c := range changingCalls() {
		t.Run(c.name, func(t *testing.T) {
			_, text, failed := s.call(c.name, c.args)
			if !failed {
				t.Fatalf("%s changed something while mcp-change was off: %s", c.name, text)
			}
			if !strings.Contains(text, "turned off changes") {
				t.Errorf("%s failed for the wrong reason: %s", c.name, text)
			}
		})
	}
	if after := s.state(); after != before {
		t.Fatalf("rows changed while mcp-change was off:\n%s\nbefore:\n%s", after, before)
	}

	for _, c := range []struct {
		name string
		args any
	}{
		{"home_feed", map[string]any{}},
		{"map_view", map[string]any{}},
	} {
		t.Run("read "+c.name, func(t *testing.T) {
			_, text, failed := s.call(c.name, c.args)
			if failed {
				t.Fatalf("%s failed with changes off: %s", c.name, text)
			}
		})
	}
}

func TestOwnAndFileSwitches(t *testing.T) {
	s := open(t)
	ownCalls := []changeCall{
		{"taste", map[string]any{}},
		{"my_items", map[string]any{"what": "liked"}},
		{"my_notes", map[string]any{}},
	}
	checkOwn := func(label string, allowed bool) {
		t.Run("mcp-own "+label, func(t *testing.T) {
			for _, c := range ownCalls {
				_, text, failed := s.call(c.name, c.args)
				if allowed && failed {
					t.Errorf("%s refused by default: %s", c.name, text)
				}
				if !allowed {
					if !failed {
						t.Errorf("%s answered with mcp-own off: %s", c.name, text)
					} else if !strings.Contains(text, "turned off reading") {
						t.Errorf("%s failed for the wrong reason: %s", c.name, text)
					}
				}
			}
		})
	}
	checkOwn("default", true)
	s.setPref("mcp-own", "off")
	checkOwn("off", false)
	s.setPref("mcp-own", "on")
	checkOwn("on", true)

	s.setPref("mcp", "off")
	fileCalls := []changeCall{
		{"list_files", map[string]any{}},
		{"search_files", map[string]any{"query": "anything"}},
		{"read_file", map[string]any{"id": "missing-file"}},
		{"save_note", map[string]any{"title": "A note", "text": "Some words."}},
	}
	for _, c := range fileCalls {
		t.Run("mcp off "+c.name, func(t *testing.T) {
			_, text, failed := s.call(c.name, c.args)
			if !failed {
				t.Fatalf("%s answered with mcp off: %s", c.name, text)
			}
			if !strings.Contains(text, "turned off reading") {
				t.Errorf("%s failed for the wrong reason: %s", c.name, text)
			}
		})
	}
}

type saidOut struct {
	Say    string `json:"say"`
	Change int64  `json:"change"`
}

type listChangesOut struct {
	Changes []struct {
		ID     int64  `json:"id"`
		Tool   string `json:"tool"`
		What   string `json:"what"`
		Undone bool   `json:"undone"`
	} `json:"changes"`
}

func (s *site) applyChange(t *testing.T, tool string, args any, phrase string) int64 {
	t.Helper()
	res, text, failed := s.call(tool, args)
	if failed {
		t.Fatalf("%s failed: %s", tool, text)
	}
	out := decodeOut[saidOut](t, res)
	if out.Change == 0 {
		t.Fatalf("%s gave no change number: %s", tool, text)
	}
	listed, listText, failed := s.call("changes", map[string]any{})
	if failed {
		t.Fatalf("changes failed: %s", listText)
	}
	var l listChangesOut
	if err := json.Unmarshal(listed.StructuredContent, &l); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range l.Changes {
		if c.ID != out.Change {
			continue
		}
		found = true
		if c.Tool != tool {
			t.Errorf("change %d says tool %q, want %q", out.Change, c.Tool, tool)
		}
		if !strings.Contains(c.What, phrase) {
			t.Errorf("change %d says %q, want it to mention %q", out.Change, c.What, phrase)
		}
		if c.Undone {
			t.Errorf("change %d is marked undone before undo", out.Change)
		}
	}
	if !found {
		t.Fatalf("changes doesn't list %d: %s", out.Change, listText)
	}
	return out.Change
}

func (s *site) applyGrow(t *testing.T, name string) int64 {
	t.Helper()
	res, text, failed := s.call("map_grow", map[string]any{"names": []string{name}})
	if failed {
		t.Fatalf("map_grow failed: %s", text)
	}
	out := decodeOut[struct {
		Did []saidOut `json:"did"`
	}](t, res)
	if len(out.Did) == 0 || out.Did[0].Change == 0 {
		t.Fatalf("map_grow gave no change number: %s", text)
	}
	return out.Did[0].Change
}

func (s *site) undoChange(t *testing.T, id int64) {
	t.Helper()
	_, text, failed := s.call("undo_change", map[string]any{"change": id})
	if failed {
		t.Fatalf("undo_change %d failed: %s", id, text)
	}
}

func (s *site) undoAgain(t *testing.T, id int64) {
	t.Helper()
	_, text, failed := s.call("undo_change", map[string]any{"change": id})
	if !failed {
		t.Fatalf("a second undo of %d worked: %s", id, text)
	}
	if !strings.Contains(strings.ToLower(text), "already") {
		t.Errorf("second undo of %d said %q", id, text)
	}
}

func TestChangesAndUndo(t *testing.T) {
	t.Run("map_add", func(t *testing.T) {
		s := open(t)
		s.fixture()
		before := s.state()
		id := s.applyChange(t, "map_add", map[string]any{
			"name": "Fresh Thing", "kind": "Band", "about": "A made-up band",
			"links": []map[string]any{{"to": "Quiet Harbor", "how": "plays with", "source": "https://example.org/proof"}},
		}, "Tied Fresh Thing to Quiet Harbor")
		s.undoChange(t, id)
		if after := s.state(); after != before {
			t.Fatalf("undo changed the rows:\n%s\nwant:\n%s", after, before)
		}
		s.undoAgain(t, id)
	})

	t.Run("map_change fix_link", func(t *testing.T) {
		s := open(t)
		s.fixture()
		before := s.state()
		id := s.applyChange(t, "map_change", map[string]any{
			"do": "fix_link", "from": "Quiet Harbor", "to": "Loud Harbor Street",
			"was": "named after", "how": "named for", "source": "https://example.org/better",
		}, "Changed the link between Quiet Harbor and Loud Harbor Street")
		s.undoChange(t, id)
		if after := s.state(); after != before {
			t.Fatalf("undo changed the rows:\n%s\nwant:\n%s", after, before)
		}
		s.undoAgain(t, id)
	})

	t.Run("map_change remove_link", func(t *testing.T) {
		s := open(t)
		s.fixture()
		before := s.state()
		id := s.applyChange(t, "map_change", map[string]any{
			"do": "remove_link", "from": "Quiet Harbor", "to": "Loud Harbor Street", "was": "named after",
		}, "Took the link")
		s.undoChange(t, id)
		if after := s.state(); after != before {
			t.Fatalf("undo changed the rows:\n%s\nwant:\n%s", after, before)
		}
		s.undoAgain(t, id)
	})

	t.Run("map_change remove_thing", func(t *testing.T) {
		s := open(t)
		s.fixture()
		now := time.Now().Unix()
		s.exec(`INSERT INTO nodes (id, label, kind) VALUES ('n-lonely', 'Lonely Thing', 'Idea')`)
		s.exec(`INSERT INTO links (a, b, how, source, found) VALUES ('n-lonely', 'n-quiet', 'mentions', 'https://example.org/note', ?)`, now)
		s.reload()
		before := s.state()
		id := s.applyChange(t, "map_change", map[string]any{"do": "remove_thing", "from": "Lonely Thing"}, "Took Lonely Thing off the map")
		s.undoChange(t, id)
		if after := s.state(); after != before {
			t.Fatalf("undo changed the rows:\n%s\nwant:\n%s", after, before)
		}
		s.undoAgain(t, id)
	})

	t.Run("let_in", func(t *testing.T) {
		s := open(t)
		s.fixture()
		before := s.state()
		id := s.applyChange(t, "let_in", map[string]any{"id": "offer1"}, `Let in "A giveaway for boats"`)
		s.undoChange(t, id)
		if after := s.state(); after != before {
			t.Fatalf("undo changed the rows:\n%s\nwant:\n%s", after, before)
		}
		s.undoAgain(t, id)
	})

	t.Run("throw_out", func(t *testing.T) {
		s := open(t)
		s.fixture()
		before := s.state()
		id := s.applyChange(t, "throw_out", map[string]any{"id": "story1", "why": "Spam and noise"}, `Threw out "A boat story"`)
		s.undoChange(t, id)
		if after := s.state(); after != before {
			t.Fatalf("undo changed the rows:\n%s\nwant:\n%s", after, before)
		}
		s.undoAgain(t, id)
	})

	for _, c := range []struct {
		do, phrase string
	}{
		{"more", "Boats comes up more often"},
		{"less", "Boats comes up less often"},
	} {
		t.Run("change_topic "+c.do, func(t *testing.T) {
			s := open(t)
			s.setPref("weight:boats", "1.2")
			beforePublic := s.state()
			beforePrefs := s.vaultState("prefs")
			id := s.applyChange(t, "change_topic", map[string]any{"topic": "boats", "do": c.do}, c.phrase)
			s.undoChange(t, id)
			if after := s.state(); after != beforePublic {
				t.Fatalf("undo changed public rows:\n%s\nwant:\n%s", after, beforePublic)
			}
			if after := s.vaultState("prefs"); after != beforePrefs {
				t.Fatalf("undo changed prefs:\n%s\nwant:\n%s", after, beforePrefs)
			}
			s.undoAgain(t, id)
		})

		t.Run("change_topic "+c.do+" without a saved weight", func(t *testing.T) {
			s := open(t)
			before := s.vaultState("prefs")
			id := s.applyChange(t, "change_topic", map[string]any{"topic": "boats", "do": c.do}, c.phrase)
			s.undoChange(t, id)
			if after := s.vaultState("prefs"); after != before {
				t.Fatalf("undo changed prefs:\n%s\nwant:\n%s", after, before)
			}
			s.undoAgain(t, id)
		})
	}

	for _, c := range []struct {
		do, phrase string
	}{
		{"stop", "Stopped showing Boats"},
		{"start", "Shows Boats again"},
	} {
		t.Run("change_topic "+c.do+" without saved topic prefs", func(t *testing.T) {
			s := open(t)
			before := s.vaultState("prefs", "topic_prefs")
			id := s.applyChange(t, "change_topic", map[string]any{"topic": "boats", "do": c.do}, c.phrase)
			s.undoChange(t, id)
			if after := s.vaultState("prefs", "topic_prefs"); after != before {
				t.Fatalf("undo changed topic prefs:\n%s\nwant:\n%s", after, before)
			}
			s.undoAgain(t, id)
		})
	}

	t.Run("change_source pause", func(t *testing.T) {
		s := open(t)
		s.exec(`INSERT INTO sources (id, kind, url, title, topic, found_by, next_at) VALUES (1, 'feed', 'https://feed.example/a', 'Boat Feed', 'boats', 'owner', 1700000000)`)
		before := s.state()
		id := s.applyChange(t, "change_source", map[string]any{"id": 1, "do": "pause"}, "Paused Boat Feed")
		s.undoChange(t, id)
		if after := s.state(); after != before {
			t.Fatalf("undo changed the rows:\n%s\nwant:\n%s", after, before)
		}
		s.undoAgain(t, id)
	})

	t.Run("change_source pause one already off", func(t *testing.T) {
		s := open(t)
		s.exec(`INSERT INTO sources (id, kind, url, title, topic, found_by, off, paused, next_at) VALUES (1, 'feed', 'https://feed.example/a', 'Boat Feed', 'boats', 'owner', 1, 0, 1700000000)`)
		before := s.state()
		id := s.applyChange(t, "change_source", map[string]any{"id": 1, "do": "pause"}, "Paused Boat Feed")
		s.undoChange(t, id)
		if after := s.state(); after != before {
			t.Fatalf("undo changed the rows:\n%s\nwant:\n%s", after, before)
		}
		s.undoAgain(t, id)
	})

	t.Run("change_source resume", func(t *testing.T) {
		s := open(t)
		s.exec(`INSERT INTO sources (id, kind, url, title, topic, found_by, off, paused, next_at) VALUES (1, 'feed', 'https://feed.example/a', 'Boat Feed', 'boats', 'owner', 1, 1, 1700000000)`)
		before := s.state()
		id := s.applyChange(t, "change_source", map[string]any{"id": 1, "do": "resume"}, "Took up Boat Feed again")
		s.undoChange(t, id)
		s.undoAgain(t, id)
		if after := s.state(); after != before {
			t.Fatalf("undo changed the rows:\n%s\nwant:\n%s", after, before)
		}
	})

	t.Run("add_source new", func(t *testing.T) {
		s := open(t)
		s.quietFetch()
		before := s.state()
		id := s.applyChange(t, "add_source", map[string]any{"kind": "feed", "url": "https://feed.example/new", "title": "New Feed", "topic": "boats"}, "Started following New Feed")
		s.undoChange(t, id)
		if after := s.state(); after != before {
			t.Fatalf("undo changed the rows:\n%s\nwant:\n%s", after, before)
		}
		s.undoAgain(t, id)
	})

	t.Run("add_source again", func(t *testing.T) {
		s := open(t)
		s.quietFetch()
		s.exec(`INSERT INTO sources (id, kind, url, title, topic, found_by, off, paused, next_at) VALUES (1, 'feed', 'https://feed.example/a', 'Boat Feed', 'boats', 'owner', 1, 1, 1700000000)`)
		before := s.state()
		id := s.applyChange(t, "add_source", map[string]any{"kind": "feed", "url": "https://feed.example/a", "title": "Boat Feed", "topic": "boats"}, "Follows Boat Feed again")
		s.undoChange(t, id)
		if after := s.state(); after != before {
			t.Fatalf("undo changed the rows:\n%s\nwant:\n%s", after, before)
		}
		s.undoAgain(t, id)
	})

	t.Run("add_topic", func(t *testing.T) {
		s := open(t)
		before := s.state()
		id := s.applyChange(t, "add_topic", map[string]any{"name": "Fishing", "about": "Things about fishing and boats"}, "Made the topic Fishing")
		s.undoChange(t, id)
		if after := s.state(); after != before {
			t.Fatalf("undo changed the rows:\n%s\nwant:\n%s", after, before)
		}
		s.undoAgain(t, id)
	})

	t.Run("map_grow new thing", func(t *testing.T) {
		s := open(t)
		s.fakeWikidata()
		before := s.state()
		id := s.applyGrow(t, "New Thing")
		s.undoChange(t, id)
		if after := s.state(); after != before {
			t.Fatalf("undo changed the rows:\n%s\nwant:\n%s", after, before)
		}
		s.undoAgain(t, id)
	})

	t.Run("map_grow thing already looked at", func(t *testing.T) {
		s := open(t)
		s.fakeWikidata()
		s.exec(`INSERT INTO nodes (id, label, kind, looked) VALUES ('n-old', 'New Thing', 'Thing', 123)`)
		s.reload()
		before := s.state()
		id := s.applyGrow(t, "New Thing")
		s.undoChange(t, id)
		if after := s.state(); after != before {
			t.Fatalf("undo changed the rows:\n%s\nwant:\n%s", after, before)
		}
		s.undoAgain(t, id)
	})

	t.Run("change_work", func(t *testing.T) {
		s := open(t)
		now := time.Now().Unix()
		s.exec(`INSERT INTO works (id, kind, title, by, year, added) VALUES ('work1', 'film', 'Old Film', 'Old Maker', 2000, ?)`, now)
		tables := append(append([]string{}, publicTables...), "works")
		before := s.state(tables...)
		id := s.applyChange(t, "change_work", map[string]any{
			"id": "work1", "title": "New Film", "by": "New Maker", "year": 2001, "kind": "film",
		}, `Set "New Film" right in the library`)
		s.undoChange(t, id)
		if after := s.state(tables...); after != before {
			t.Fatalf("undo changed the rows:\n%s\nwant:\n%s", after, before)
		}
		s.undoAgain(t, id)
	})

	const page = `<!doctype html><html><head><title>Boat Page</title></head><body><article><h1>Boat Page</h1><p>Boats sit in the quiet harbor every morning while the people who live there mend their nets and talk about the weather and the water and the long trip north. It is a good life by the sea, with salt in the air and stories told each evening.</p></article></body></html>`

	t.Run("add_page new", func(t *testing.T) {
		s := open(t)
		s.fakePage(page)
		before := s.state()
		id := s.applyChange(t, "add_page", map[string]any{"url": "https://example.org/page", "topic": "boats"}, "Added")
		s.undoChange(t, id)
		if after := s.state(); after != before {
			t.Fatalf("undo changed the rows:\n%s\nwant:\n%s", after, before)
		}
		s.undoAgain(t, id)
	})

	t.Run("add_page existing", func(t *testing.T) {
		s := open(t)
		s.fakePage(page)
		raw := "https://example.org/page"
		now := time.Now().Unix()
		s.exec(`INSERT INTO items (id, topic, kind, title, by, site, url, date, added, lede, body, read_state, kept, fit, mine, refused, why) VALUES (?, 'boats', 'article', 'Old Page', 'Someone', 'example.org', ?, ?, ?, 'old lede', 'old body', 'short', 1, 1, 0, '', 'old why')`, store.ID(store.Canonical(raw)), raw, now, now)
		before := s.state()
		id := s.applyChange(t, "add_page", map[string]any{"url": raw, "topic": "boats"}, "Added")
		s.undoChange(t, id)
		if after := s.state(); after != before {
			t.Fatalf("undo changed the rows:\n%s\nwant:\n%s", after, before)
		}
		s.undoAgain(t, id)
	})

	t.Run("save_note", func(t *testing.T) {
		s := open(t)
		beforePublic := s.state()
		beforeFiles := len(s.listFiles())
		id := s.applyChange(t, "save_note", map[string]any{"title": "Map notes", "text": "Some words about boats."}, `Saved "Map notes" in your files`)
		if n := len(s.listFiles()); n != beforeFiles+1 {
			t.Fatalf("list_files has %d files after saving, want %d", n, beforeFiles+1)
		}
		s.undoChange(t, id)
		if n := len(s.listFiles()); n != beforeFiles {
			t.Fatalf("list_files has %d files after undo, want %d", n, beforeFiles)
		}
		if after := s.state(); after != beforePublic {
			t.Fatalf("undo changed public rows:\n%s\nwant:\n%s", after, beforePublic)
		}
		s.undoAgain(t, id)
	})
}

func TestMapAddRefusesBadLinks(t *testing.T) {
	for _, c := range []struct {
		name string
		args any
	}{
		{"no source", map[string]any{"name": "Fresh Thing", "links": []map[string]any{{"to": "Quiet Harbor", "how": "knows", "source": ""}}}},
		{"source is not a web address", map[string]any{"name": "Fresh Thing", "links": []map[string]any{{"to": "Quiet Harbor", "how": "knows", "source": "not a web address"}}}},
		{"source is a missing item", map[string]any{"name": "Fresh Thing", "links": []map[string]any{{"to": "Quiet Harbor", "how": "knows", "source": "[missing-item]"}}}},
		{"target does not exist", map[string]any{"name": "Fresh Thing", "links": []map[string]any{{"to": "Missing Thing", "how": "knows", "source": "https://example.org/proof"}}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := open(t)
			_, text, failed := s.call("map_add", c.args)
			if !failed {
				t.Fatalf("map_add accepted a link with %s: %s", c.name, text)
			}
		})
	}
}

func TestFeedTextStaysJSONAndIsCut(t *testing.T) {
	s := open(t)
	nasty := "He said \"hello\" <tag> & \x00 " + strings.Repeat("a", 20000)
	now := time.Now().Unix()
	s.exec(`INSERT INTO items (id, topic, kind, title, by, site, url, date, added, lede, body, fit) VALUES ('loud1', 'boats', 'post', 'A loud post', 'Someone', 'example.org', 'https://example.org/loud1', ?, ?, ?, ?, 1)`, now, now, nasty, nasty)

	t.Run("valid JSON", func(t *testing.T) {
		for _, c := range []struct {
			name string
			args any
		}{
			{"home_feed", map[string]any{}},
			{"read_item", map[string]any{"id": "loud1"}},
		} {
			w := s.rpcPost("tools/call", map[string]any{"name": c.name, "arguments": c.args})
			if !json.Valid(w.Body.Bytes()) {
				t.Fatalf("%s returned invalid JSON: %q", c.name, w.Body.String())
			}
			if bytes.IndexByte(w.Body.Bytes(), 0) >= 0 {
				t.Fatalf("%s returned a raw null byte", c.name)
			}
		}
	})

	t.Run("feed text is cut", func(t *testing.T) {
		res, text, failed := s.call("home_feed", map[string]any{})
		if failed {
			t.Fatal(text)
		}
		out := decodeOut[struct {
			Items []struct {
				ID    string `json:"id"`
				First string `json:"first"`
			} `json:"items"`
		}](t, res)
		if len(out.Items) != 1 || out.Items[0].ID != "loud1" {
			t.Fatalf("home_feed items: %+v", out.Items)
		}
		if n := utf8.RuneCountInString(out.Items[0].First); n >= 20000 {
			t.Fatalf("home_feed returns all %d letters of an item's text without cutting it", n)
		}
	})

	t.Run("read_item text is cut", func(t *testing.T) {
		res, text, failed := s.call("read_item", map[string]any{"id": "loud1"})
		if failed {
			t.Fatal(text)
		}
		out := decodeOut[struct {
			Text string `json:"text"`
		}](t, res)
		if n := utf8.RuneCountInString(out.Text); n >= 20000 {
			t.Fatalf("read_item returns all %d letters of an item's text without cutting it", n)
		}
	})
}

func TestBadRequestsAreErrors(t *testing.T) {
	s := open(t)
	for _, body := range []string{"not json", "{", `{"jsonrpc":"2.0"`} {
		w := s.post([]byte(body))
		if w.Code >= 500 {
			t.Errorf("a malformed body %q caused %d", body, w.Code)
		}
		if w.Code == 200 {
			var r rpcReply
			if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil || r.Error == nil {
				t.Errorf("a malformed body %q got %d %s", body, w.Code, w.Body)
			}
		}
	}

	if _, text, failed := s.call("no_such_tool", map[string]any{}); !failed {
		t.Errorf("an unknown tool worked: %s", text)
	}

	for _, c := range []struct {
		name string
		args any
	}{
		{"map_view", map[string]any{"count": "many"}},
		{"search", map[string]any{"count": []string{"x"}}},
		{"read_item", map[string]any{"id": 12}},
		{"undo_change", map[string]any{"change": "one"}},
		{"map_add", map[string]any{"name": "Fresh Thing", "links": "not a list"}},
	} {
		_, text, failed := s.call(c.name, c.args)
		if !failed {
			t.Errorf("%s accepted wrong argument types: %s", c.name, text)
		}
	}
}

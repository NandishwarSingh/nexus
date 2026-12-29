package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestFits(t *testing.T) {
	const films = `\b(kung ?fu|ann example|shaolin|sword master)\b`
	for _, c := range []struct {
		title, must, never string
		want               bool
	}{
		{"BOATS (Part 1) Movie Reaction! | Aamir Khan", films, "", false},
		{"Ann Example returns as Asian Hawk", films, "", true},
		{"Sword Master REACTION!", films, `\breact(s|ion|ing)?\b`, false},
		{"Thoughts on GTA 6 After 20+ Hours", `\b(song|official|audio)\b`, "", false},
		{"Anything at all", "", "", true},
		{"A broken pattern lets nothing through", "(", "", false},
	} {
		if got := Fits(c.title, c.must, c.never); got != c.want {
			t.Errorf("%q: %v", c.title, got)
		}
	}
}

func TestSameStory(t *testing.T) {
	a := "Man Takes Mumbai Auto Driver To Test Singer Concert, Singer Reacts To Viral Video"
	if !SameStory(a, "Fan invites auto driver to Test Singer's concert in Mumbai, singer reacts to viral video") {
		t.Error("the same evening counted twice")
	}
	if SameStory(a, "Test Singer announces a new album for spring") {
		t.Error("two stories about one singer are two stories")
	}
}

// What the owner takes out of the file is gone from the feed, and what a mixed channel brings in is checked one by one.
func TestTheFileDecides(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(ctx, filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	load := func(s string) {
		t.Helper()
		p := filepath.Join(dir, "sources.json")
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := d.LoadSeed(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	load(`{"topics": [
		{"id": "films", "name": "Sword films", "slot": "like", "sources": [{"kind": "youtube", "url": "https://a.example/mixed", "title": "Mixed"}]},
		{"id": "pitches", "name": "Pitches", "slot": "like", "sources": [{"kind": "youtube", "url": "https://a.example/pitches", "title": "Pitches"}]}],
		"items": [{"Topic": "pitches", "Kind": "video", "Title": "Picked once", "URL": "https://a.example/picked"}]}`)
	put := func(topic, source, title string) {
		t.Helper()
		var id int64
		if err := d.QueryRowContext(ctx, `SELECT id FROM sources WHERE title = ?`, source).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Put(ctx, Item{Source: sql.NullInt64{Int64: id, Valid: true}, Topic: topic, Kind: "video", Title: title, URL: "https://a.example/" + ID(title), Views: 9000, Likes: 400}); err != nil {
			t.Fatal(err)
		}
		if err := d.Judge(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	put("films", "Mixed", "BOATS, the whole story in ten minutes")
	put("films", "Mixed", "Ann Example explains a fight")
	put("pitches", "Pitches", "A company for perfume")
	shown := func() (out []string) {
		l, err := d.Items(ctx, `WHERE date > 0 ORDER BY title`)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range l {
			out = append(out, i.Title)
		}
		return
	}
	if got := shown(); len(got) != 4 {
		t.Fatalf("before: %q", got)
	}
	load(`{"topics": [{"id": "films", "name": "Sword films", "slot": "like", "weight": 2, "sources": [{"kind": "youtube", "url": "https://a.example/mixed", "title": "Mixed", "must": "ann example|sword"}]}]}`)
	if got := shown(); !slices.Equal(got, []string{"Ann Example explains a fight"}) {
		t.Fatalf("after: %q", got)
	}
	on, err := d.Sources(ctx, `WHERE off = 0`)
	if err != nil || len(on) != 1 || on[0].Title != "Mixed" {
		t.Fatalf("sources still on: %+v (%v)", on, err)
	}
	// Nothing was thrown away, so putting it back brings it back.
	load(`{"topics": [{"id": "pitches", "name": "Pitches", "slot": "like", "sources": [{"kind": "youtube", "url": "https://a.example/pitches", "title": "Pitches"}]}]}`)
	if got := shown(); !slices.Equal(got, []string{"A company for perfume"}) {
		t.Fatalf("back again: %q", got)
	}
}

func TestALinkPutAnotherWayReplacesTheOldOne(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	d, err := Open(ctx, filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	p := filepath.Join(dir, "sources.json")
	for _, how := range []string{"plays the lead", "plays the lead", "has the main part"} {
		s := fmt.Sprintf(`{"nodes": [{"id": "a", "label": "A", "kind": "film"}, {"id": "b", "label": "B", "kind": "person"}],
			"links": [{"a": "a", "b": "b", "how": %q, "source": "A book"}, {"a": "a", "b": "b", "how": "wrote it", "source": "Another book"}]}`, how)
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := d.LoadSeed(ctx, p); err != nil {
			t.Fatal(err)
		}
		var got string
		if err := d.QueryRowContext(ctx, `SELECT group_concat(how, ', ' ORDER BY how) FROM links`).Scan(&got); err != nil || got != how+", wrote it" {
			t.Fatalf("links say %q, %v", got, err)
		}
	}
}

func TestAPrivateTopicStaysOffTheMap(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	d, err := Open(ctx, filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	load := func(topic string) error {
		p := filepath.Join(dir, "sources.json")
		if err := os.WriteFile(p, []byte(`{"topics":[{"id":"open","name":"Boats"},`+topic+`],"nodes":[{"ID":"college","Label":"College"}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		return d.LoadSeed(ctx, p)
	}
	if load(`{"id":"campus","name":"College","private":true,"node":"college"}`) == nil {
		t.Error("a private topic got a place on a map that visitors can open")
	}
	if err := load(`{"id":"campus","name":"College","private":true}`); err != nil {
		t.Fatal(err)
	}
	mine, _ := d.Topics(ctx)
	theirs, _ := d.Visitor().Topics(ctx)
	if len(mine) != 2 || !mine[1].Private || len(theirs) != 1 || theirs[0].ID != "open" {
		t.Errorf("the owner sees %+v, a visitor %+v", mine, theirs)
	}
}

func TestAShorterWaitCountsAtOnce(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	d, err := Open(ctx, filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	load := func(every int) {
		t.Helper()
		p := filepath.Join(dir, "sources.json")
		s := fmt.Sprintf(`{"topics":[{"id":"boats","name":"Boats","sources":[{"kind":"feed","url":"https://a.example/read","title":"Read","every":%[1]d},{"kind":"feed","url":"https://a.example/failing","title":"Failing","every":%[1]d},{"kind":"feed","url":"https://a.example/never","title":"Never","every":%[1]d}]}]}`, every)
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := d.LoadSeed(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	next := func(title string) (n int64) {
		t.Helper()
		if err := d.QueryRowContext(ctx, `SELECT next_at FROM sources WHERE title = ?`, title).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	load(86400)
	// Both were read at 1000000. One of them has failed since and has to wait.
	if _, err := d.ExecContext(ctx, `UPDATE sources SET last_ok = 1000000, next_at = 1086400, fails = title = 'Failing' WHERE title <> 'Never'`); err != nil {
		t.Fatal(err)
	}
	never := next("Never")
	load(28800)
	if n := next("Read"); n != 1028800 {
		t.Errorf("read again at %d, want eight hours after the last time", n)
	}
	if n := next("Failing"); n != 1086400 {
		t.Errorf("a failing source is asked at %d, before its wait is over", n)
	}
	if n := next("Never"); n != never {
		t.Errorf("one that was never read moved from %d to %d", never, n)
	}
	load(86400)
	if n := next("Read"); n != 1028800 {
		t.Errorf("a longer wait moved the next time to %d", n)
	}
}

func TestTheFileCanPutAWrongMatchRight(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	d, err := Open(ctx, filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	load := func(page string) error {
		p := filepath.Join(dir, "sources.json")
		s := fmt.Sprintf(`{"topics":[{"id":"boats","name":"Boats","node":"heron"}],"nodes":[{"ID":"heron","Label":"Heron","Kind":"Agency","Topic":"boats","Wikidata":%q},{"ID":"lake","Label":"Lake"}],
			"links":[{"A":"heron","B":"lake","How":"Watches over","Source":"https://a.example/lake"}]}`, page)
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		return d.LoadSeed(ctx, p)
	}
	if err := load("Q31"); err != nil {
		t.Fatal(err)
	}
	// The wrong page was looked up. It brought a text and two things, one of which is tied to something else too.
	// The right one is on the map as well, under another name.
	if _, err := d.ExecContext(ctx, `UPDATE nodes SET about = 'genus of plants', looked = 5 WHERE id = 'heron';
		INSERT INTO nodes (id, label, wd) VALUES ('Q71', 'A botanist', 'Q71'), ('Q72', 'A garden', 'Q72'), ('Q32', 'Heron Agency', 'Q32');
		INSERT INTO links (a, b, how, source, found) VALUES ('heron', 'Q71', 'named by', 'https://www.wikidata.org/wiki/Q31', 5), ('Q72', 'heron', 'grows', 'https://www.wikidata.org/wiki/Q31', 5), ('Q72', 'lake', 'lies at', 'https://www.wikidata.org/wiki/Q72', 5), ('Q32', 'lake', 'owns', 'https://www.wikidata.org/wiki/Q32', 5)`); err != nil {
		t.Fatal(err)
	}
	if err := load("Q32"); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := d.QueryRowContext(ctx, `SELECT wd || about || looked || (SELECT group_concat(a || '>' || b, ' ' ORDER BY a, b) FROM links) || (SELECT group_concat(id, ' ' ORDER BY id) FROM nodes) FROM nodes WHERE id = 'heron'`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "Q320" + "Q72>lake heron>lake heron>lake" + "Q72 heron lake"; got != want {
		t.Errorf("after the right page: %q, want %q", got, want)
	}
	// Reading the same file again must not make it look everything up again.
	if _, err := d.ExecContext(ctx, `UPDATE nodes SET about = 'agency', looked = 9 WHERE id = 'heron'`); err != nil {
		t.Fatal(err)
	}
	if err := load("Q32"); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRowContext(ctx, `SELECT about || looked FROM nodes WHERE id = 'heron'`).Scan(&got); err != nil || got != "agency9" {
		t.Errorf("read again: %q %v", got, err)
	}
	if err := load("none"); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRowContext(ctx, `SELECT wd || about FROM nodes WHERE id = 'heron'`).Scan(&got); err != nil || got != "-" {
		t.Errorf("without a page: %q %v", got, err)
	}
	if load("heron") == nil {
		t.Error("took a word for a Wikidata id")
	}
}

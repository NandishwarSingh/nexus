package store

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestWhatComesIn(t *testing.T) {
	now := time.Now()
	ago := func(days float64) int64 { return now.Add(-time.Duration(days * 24 * float64(time.Hour))).Unix() }
	var l []Item
	for k := range 15 {
		l = append(l, Item{Kind: "video", YT: "x", Date: ago(float64(10 + 20*k)), Views: 100000, Likes: 4000})
	}
	big := usual(l, Source{}, now)
	films := Source{Must: `kung ?fu|ann example|drunken master`}
	video := func(title string, days float64, views, likes int64) Item {
		return Item{Kind: "video", YT: "x", Title: title, Date: ago(days), Added: ago(days), Views: views, Likes: likes}
	}
	for _, c := range []struct {
		name string
		i    Item
		s    Source
		u    Usual
		want int
		why  string
	}{
		{"a film reaction in the wrong place", video("BOATS (Part 1) Movie Reaction! | Aamir Khan", 9, 90000, 4000), films, big, out, "It isn't about this topic"},
		{"a reaction to the right film", video("Sword Master REACTION", 9, 90000, 4000), films, big, out, "It's someone reacting to something else"},
		{"a good one", video("Ann Example explains a fight", 9, 90000, 4000), films, big, in, ""},
		{"a flop on a big channel", video("Ann Example explains a chair", 90, 9000, 400), films, big, out, "Few people watched it"},
		{"the same numbers on a small channel", video("Ann Example explains a chair", 90, 9000, 400), films, Usual{views: 8000, likes: 300, rate: 0.04, age: 90}, in, ""},
		{"watched but not liked", video("Ann Example explains a door", 90, 90000, 900), films, big, out, "The people who watched it didn't like it much"},
		{"watched by twice as many, so fewer of them liked it", video("Ann Example explains a roof", 90, 400000, 4000), films, big, in, ""},
		{"an hour old", video("Ann Example explains a lamp", 0.04, 300, 20), films, big, wait, "Too new to tell"},
		{"an advert", Item{Kind: "article", Title: "Get the whole box set at 40% off", Date: ago(1)}, Source{}, Usual{}, out, "It's an advert"},
		{"gossip", Item{Kind: "article", Title: "Singer spotted with mystery girlfriend", Date: ago(1)}, Source{}, Usual{}, out, "It's gossip"},
		{"bait", Item{Kind: "article", Title: "Here's why everyone is talking about Linux", Date: ago(1)}, Source{}, Usual{}, out, "It's written to be clicked, not read"},
		{"nothing to read", Item{Kind: "article", Title: "A new kernel", ReadState: "short", Date: ago(1)}, Source{}, Usual{}, out, "There's almost nothing to read"},
		{"a real article", Item{Kind: "article", Title: "A new kernel", ReadState: "read", Date: ago(1)}, Source{}, Usual{}, in, ""},
		{"a post nobody cared for", Item{Kind: "post", Title: "Look at my desk", Likes: 6, Date: ago(5)}, Source{}, Usual{likes: 200, age: 5}, out, "Few people liked it"},
	} {
		if got, why := judge(c.i, c.s, c.u, "", false, now); got != c.want || why != c.why {
			t.Errorf("%s: %d %q, want %d %q", c.name, got, why, c.want, c.why)
		}
	}
	fresh := Item{Kind: "article", Title: "A new kernel", ReadState: "read", Date: ago(0.1), Added: ago(0.1)}
	if got, _ := judge(fresh, Source{}, Usual{}, "", true, now); got != wait {
		t.Error("with a reader there, a new thing waits for it")
	}
	fresh.Added = ago(1)
	if got, _ := judge(fresh, Source{}, Usual{}, "", true, now); got != in {
		t.Error("when the reader never answers, things still come in")
	}
	if got, why := judge(fresh, Source{}, Usual{}, "A dull list", true, now); got != out || why != "A dull list" {
		t.Errorf("the reader said no and got %d %q", got, why)
	}
}

func TestTheOwnerHasTheLastWord(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(`INSERT INTO topics (id, name) VALUES ('a', 'A'); INSERT INTO sources (id, kind, url, topic) VALUES (1, 'feed', 'https://a.example/feed', 'a')`); err != nil {
		t.Fatal(err)
	}
	for k, title := range []string{"A quiet story", "Win this giveaway"} {
		if _, err := d.Put(ctx, Item{ID: fmt.Sprint(k), Source: sql.NullInt64{Int64: 1, Valid: true}, Topic: "a", Kind: "article", Title: title, URL: fmt.Sprintf("https://a.example/%d", k)}); err != nil {
			t.Fatal(err)
		}
	}
	count := func() int {
		l, err := d.Items(ctx, `WHERE topic = 'a'`)
		if err != nil {
			t.Fatal(err)
		}
		return len(l)
	}
	if n := count(); n != 0 {
		t.Fatalf("%d things came in before anyone looked at them", n)
	}
	if err := d.Judge(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 1 {
		t.Fatalf("%d things are in, want the story", n)
	}
	l, why, in, waiting, err := d.TurnedAway(ctx, 10)
	if err != nil || len(l) != 1 || l[0].Title != "Win this giveaway" || why["It's an advert"] != 1 || in != 1 || waiting != 0 {
		t.Fatalf("turned away: %+v %v %d %d %v", l, why, in, waiting, err)
	}
	if err := d.Let(ctx, "1"); err != nil {
		t.Fatal(err)
	}
	if err := d.Judge(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 2 {
		t.Fatalf("%d things are in, the owner let the second one in", n)
	}
	if err := d.Let(ctx, "nothing"); err != sql.ErrNoRows {
		t.Fatalf("letting in what isn't there: %v", err)
	}
}

package hub

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

func song(id, by, title string, date, views int64) store.Item {
	return store.Item{ID: id, Topic: "music", Kind: "song", Title: title, By: by, Date: date, Views: views}
}

func TestAnAlbumIsOneBundle(t *testing.T) {
	date := int64(1_700_000_000)
	var l []store.Item
	for i := 1; i <= 11; i++ {
		title := fmt.Sprintf("Song %d - The Singer | Monsoon Nights | Official Audio", i)
		switch i {
		case 1:
			title += " ft. A"
		case 2:
			title += " (feat. B & C)"
		case 3:
			title += " x D"
		}
		l = append(l, song(fmt.Sprintf("s%02d", i), "The Singer", title, date, int64(i)))
	}
	groups := clusters(l)
	if len(groups) != 1 || len(groups[0]) != 11 {
		t.Fatalf("clusters: %d groups, sizes %v", len(groups), sizes(groups))
	}
	lead, bundles := bundled(l, nil)
	best := lead["s01"]
	if best != "s11" {
		t.Fatalf("the most watched should stand for the rest: %q", best)
	}
	for _, i := range l {
		if lead[i.ID] != best {
			t.Errorf("%s leads to %q, want %q", i.ID, lead[i.ID], best)
		}
	}
	b := bundles[best]
	if b == nil || b.N != 11 || b.Name != "Monsoon Nights" || b.With != 4 {
		t.Fatalf("bundle: %+v", b)
	}
}

func sizes(groups [][]store.Item) []int {
	out := make([]int, len(groups))
	for k, g := range groups {
		out[k] = len(g)
	}
	return out
}

func TestTwoSongsAreNoBundle(t *testing.T) {
	date := int64(1_700_000_000)
	l := []store.Item{
		song("a", "The Singer", "Song A - The Singer | Monsoon Nights | Official Audio", date, 1),
		song("b", "The Singer", "Song B - The Singer | Monsoon Nights | Official Audio", date, 2),
	}
	if groups := clusters(l); len(groups) != 0 {
		t.Fatalf("two songs made %d bundles", len(groups))
	}
	lead, bundles := bundled(l, nil)
	if len(lead) != 0 || len(bundles) != 0 {
		t.Fatalf("two songs: lead %v, bundles %v", lead, bundles)
	}
}

func TestSongsTwentyDaysApartAreTwoReleases(t *testing.T) {
	date := int64(1_700_000_000)
	var l []store.Item
	for i := range 3 {
		l = append(l, song(fmt.Sprintf("a%d", i), "The Singer", fmt.Sprintf("Old %d - The Singer | First Album | Official Audio", i), date, 1))
	}
	for i := range 3 {
		l = append(l, song(fmt.Sprintf("b%d", i), "The Singer", fmt.Sprintf("New %d - The Singer | Second Album | Official Audio", i), date+20*24*3600, 1))
	}
	groups := clusters(l)
	if len(groups) != 2 || len(groups[0]) != 3 || len(groups[1]) != 3 {
		t.Fatalf("clusters: %d groups, sizes %v", len(groups), sizes(groups))
	}
}

func TestSongsOfTwoMakersNeverMix(t *testing.T) {
	date := int64(1_700_000_000)
	var l []store.Item
	for i := range 3 {
		l = append(l, song(fmt.Sprintf("a%d", i), "Maker One", fmt.Sprintf("Song %d - Maker One | Shared Name | Official Audio", i), date, 1))
		l = append(l, song(fmt.Sprintf("b%d", i), "Maker Two", fmt.Sprintf("Song %d - Maker Two | Shared Name | Official Audio", i), date, 1))
	}
	groups := clusters(l)
	if len(groups) != 2 {
		t.Fatalf("clusters: %d groups, sizes %v", len(groups), sizes(groups))
	}
	for _, g := range groups {
		for _, i := range g {
			if i.By != g[0].By {
				t.Errorf("two makers in one bundle: %q and %q", i.By, g[0].By)
			}
		}
	}
}

func TestVideosWithTheSameFirstWordsAreOneSeries(t *testing.T) {
	a, b := "Building an 8-bit computer #12 clock", "Building an 8-bit computer #13 clock"
	if series(a) == "" || series(a) != series(b) {
		t.Errorf("series(%q) = %q, series(%q) = %q", a, series(a), b, series(b))
	}
	if series(a) != "building an -bit" {
		t.Fatalf("series: %q", series(a))
	}
	var l []store.Item
	for i := range 3 {
		l = append(l, store.Item{
			ID: fmt.Sprintf("v%d", i), Topic: "computers", Kind: "video", By: "A Builder",
			Title: fmt.Sprintf("Building an 8-bit computer #%d clock", 10+i), Date: int64(1_700_000_000 + i*100*24*3600),
		})
	}
	groups := clusters(l)
	if len(groups) != 1 || len(groups[0]) != 3 {
		t.Fatalf("clusters: %d groups, sizes %v", len(groups), sizes(groups))
	}
}

func TestShortTitlesAreNoSeries(t *testing.T) {
	for _, title := range []string{"Building an 8-bit", "One two three", ""} {
		if got := series(title); got != "" {
			t.Errorf("series(%q) = %q, want none", title, got)
		}
	}
	var l []store.Item
	for i := range 3 {
		l = append(l, store.Item{ID: fmt.Sprintf("v%d", i), Topic: "computers", Kind: "video", By: "A Builder", Title: fmt.Sprintf("Short %d", i), Date: 1})
	}
	if groups := clusters(l); len(groups) != 0 {
		t.Fatalf("short video titles made a series: %v", sizes(groups))
	}
}

func TestKeptItemsAndArticlesAreNeverInOne(t *testing.T) {
	date := int64(1_700_000_000)
	var l []store.Item
	for i := range 4 {
		item := song(fmt.Sprintf("s%d", i), "The Singer", fmt.Sprintf("Song %d - The Singer | Monsoon Nights | Official Audio", i), date, 1)
		if i == 0 {
			item.Kept = true
		}
		l = append(l, item)
	}
	groups := clusters(l)
	if len(groups) != 1 || len(groups[0]) != 3 {
		t.Fatalf("kept item: %d groups, sizes %v", len(groups), sizes(groups))
	}
	for _, i := range groups[0] {
		if i.Kept {
			t.Fatal("a kept item was in a bundle")
		}
	}
	var articles []store.Item
	for i := range 3 {
		articles = append(articles, store.Item{ID: fmt.Sprintf("a%d", i), Topic: "news", Kind: "article", By: "A Paper", Title: fmt.Sprintf("Story %d about boats", i), Date: date})
	}
	if groups := clusters(articles); len(groups) != 0 {
		t.Fatalf("articles made a bundle: %v", sizes(groups))
	}
}

func TestTheMostWatchedStandsForTheBundle(t *testing.T) {
	date := int64(1_700_000_000)
	l := []store.Item{
		song("a", "The Singer", "Song A - The Singer | Monsoon Nights | Official Audio", date, 10),
		song("b", "The Singer", "Song B - The Singer | Monsoon Nights | Official Audio", date+10, 50),
		song("c", "The Singer", "Song C - The Singer | Monsoon Nights | Official Audio", date+20, 20),
	}
	lead, bundles := bundled(l, nil)
	for _, i := range l {
		if lead[i.ID] != "b" {
			t.Errorf("%s leads to %q, want b", i.ID, lead[i.ID])
		}
	}
	if bundles["b"] == nil || bundles["a"] != nil || bundles["c"] != nil {
		t.Fatalf("bundles: %+v", bundles)
	}
}

func TestASkippedItemHidesTheWholeBundle(t *testing.T) {
	date := int64(1_700_000_000)
	l := []store.Item{
		song("a", "The Singer", "Song A - The Singer | Monsoon Nights | Official Audio", date, 10),
		song("b", "The Singer", "Song B - The Singer | Monsoon Nights | Official Audio", date, 50),
		song("c", "The Singer", "Song C - The Singer | Monsoon Nights | Official Audio", date, 20),
	}
	lead, _ := bundled(l, map[string]bool{"a": true})
	for _, i := range l {
		if lead[i.ID] != "-" {
			t.Errorf("%s leads to %q, want -", i.ID, lead[i.ID])
		}
	}
}

func TestNoItemsMakeNoBundles(t *testing.T) {
	if groups := clusters(nil); len(groups) != 0 {
		t.Fatalf("clusters(nil) = %v", groups)
	}
	lead, bundles := bundled(nil, nil)
	if len(lead) != 0 || len(bundles) != 0 {
		t.Fatalf("bundled(nil): %v %v", lead, bundles)
	}
}

func TestSameDatesGiveTheSameResult(t *testing.T) {
	date := int64(1_700_000_000)
	var l []store.Item
	for i := range 4 {
		l = append(l, song(fmt.Sprintf("s%d", i), "The Singer", fmt.Sprintf("Song %d - The Singer | Monsoon Nights | Official Audio", i), date, 0))
	}
	firstLead, firstBundles := bundled(l, nil)
	for range 25 {
		lead, bundles := bundled(l, nil)
		if !reflect.DeepEqual(lead, firstLead) || !reflect.DeepEqual(bundles, firstBundles) {
			t.Fatalf("same input gave a different result:\nfirst: %v %+v\nnow: %v %+v", firstLead, firstBundles, lead, bundles)
		}
	}
}

func TestSumNamesTheAlbumAndCountsGuests(t *testing.T) {
	date := int64(1_700_000_000)
	l := []store.Item{
		song("a", "The Singer", "First - The Singer | Monsoon Nights | Official Audio ft. A", date, 1),
		song("b", "The Singer", "Second - The Singer | Monsoon Nights | Official Audio (feat. B & C)", date, 2),
		song("c", "The Singer", "Third - The Singer | Monsoon Nights | Official Audio x D", date, 3),
	}
	b := sum(l)
	if b == nil || b.N != 3 || b.Name != "Monsoon Nights" || b.With != 4 {
		t.Fatalf("sum: %+v", b)
	}
}

func TestHindiSongsMakeOneBundle(t *testing.T) {
	date := int64(1_700_000_000)
	var l []store.Item
	for i := range 4 {
		title := fmt.Sprintf("गीत %d - सिंगर | प्यार का सफर | Official Audio", i)
		if i == 0 {
			title += " (ft. कुमार)"
		}
		l = append(l, song(fmt.Sprintf("h%d", i), "सिंगर", title, date, int64(i)))
	}
	groups := clusters(l)
	if len(groups) != 1 || len(groups[0]) != 4 {
		t.Fatalf("clusters: %d groups, sizes %v", len(groups), sizes(groups))
	}
	lead, bundles := bundled(l, nil)
	b := bundles[lead["h0"]]
	if b == nil || b.N != 4 || b.Name != "प्यार का सफर" || b.With != 1 {
		t.Fatalf("bundle: %+v", b)
	}
}

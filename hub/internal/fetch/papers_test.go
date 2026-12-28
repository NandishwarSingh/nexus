package fetch

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// servePapers answers every request with one body and points the reader at itself.
func servePapers(t *testing.T, status int, body string) {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	c, api, g := safehttp.Client, papersAPI, gap
	safehttp.Client, papersAPI, gap = s.Client(), s.URL, 0
	t.Cleanup(func() {
		s.Close()
		safehttp.Client, papersAPI, gap = c, api, g
	})
}

func hfEntry(id, title string, upvotes int64) map[string]any {
	published := time.Now().UTC().Add(-24 * time.Hour).Truncate(time.Second)
	return map[string]any{
		"paper": map[string]any{
			"id": id, "title": title, "summary": "The abstract, one long paragraph.",
			"publishedAt": published.Format("2006-01-02T15:04:05.000Z"),
			"upvotes":     upvotes,
			"authors":     []map[string]any{{"name": "Ann Example", "hidden": false}},
		},
		"thumbnail": "https://cdn-thumbnails.huggingface.co/social-thumbnails/papers/" + id + ".png",
	}
}

func paperOf(e map[string]any) map[string]any { return e["paper"].(map[string]any) }

func paperList(t *testing.T, entries ...map[string]any) string {
	t.Helper()
	b, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestPapersEveryField(t *testing.T) {
	published := time.Now().UTC().Add(-24 * time.Hour).Truncate(time.Second)
	entry := map[string]any{
		"paper": map[string]any{
			"id":                 "2612.01234",
			"authors":            []map[string]any{{"name": "Ann Example", "hidden": false}, {"name": "Bob Example"}},
			"publishedAt":        published.Format("2006-01-02T15:04:05.000Z"),
			"submittedOnDailyAt": published.Add(2 * time.Hour).Format("2006-01-02T15:04:05.000Z"),
			"title":              "A TITLE\nOVER TWO LINES",
			"summary":            "The abstract, one long paragraph.",
			"upvotes":            87,
			"ai_summary":         "One plain sentence.",
			"ai_keywords":        []string{"x"},
			"githubRepo":         "https://github.com/a/b",
			"githubStars":        120,
			"organization":       map[string]any{"name": "Some Lab"},
		},
		"publishedAt": published.Format("2006-01-02T15:04:05.000Z"),
		"title":       "A TITLE",
		"summary":     "The abstract.",
		"thumbnail":   "https://cdn-thumbnails.huggingface.co/social-thumbnails/papers/2612.01234.png",
		"numComments": 3,
	}
	servePapers(t, http.StatusOK, paperList(t, entry))
	items, err := readPapers(context.Background(), &Fetcher{}, &store.Source{URL: "papers:daily"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("got %d items", len(items))
	}
	it := items[0]
	if it.Kind != "article" || it.Title != "A TITLE OVER TWO LINES" || it.By != "Ann Example and 1 more" ||
		it.Site != "arXiv" || it.URL != "https://arxiv.org/abs/2612.01234" || it.Date != published.Unix() ||
		it.Likes != 87 || it.Lede != "One plain sentence." ||
		it.Body != "The abstract, one long paragraph.\n\nCode: https://github.com/a/b" ||
		it.Img != "https://cdn-thumbnails.huggingface.co/social-thumbnails/papers/2612.01234.png" {
		t.Errorf("the item: %+v", it)
	}
}

func TestPapersAuthors(t *testing.T) {
	cases := []struct {
		name    string
		authors []map[string]any
		want    string
	}{
		{"one author", []map[string]any{{"name": "Ann Example"}}, "Ann Example"},
		{"two authors", []map[string]any{{"name": "Ann Example"}, {"name": "Bob Example"}}, "Ann Example and 1 more"},
		{"three authors", []map[string]any{{"name": "Ann Example"}, {"name": "Bob Example"}, {"name": "Cid Example"}}, "Ann Example and 2 more"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := hfEntry("2612.01234", "A paper", 20)
			paperOf(e)["authors"] = c.authors
			servePapers(t, http.StatusOK, paperList(t, e))
			items, err := readPapers(context.Background(), &Fetcher{}, &store.Source{URL: "papers:daily"})
			if err != nil {
				t.Fatal(err)
			}
			if len(items) != 1 || items[0].By != c.want {
				t.Errorf("authors %+v, want %q", items, c.want)
			}
		})
	}
}

func TestPapersMissingFields(t *testing.T) {
	published := time.Now().UTC().Add(-24 * time.Hour).Truncate(time.Second)
	e := map[string]any{
		"paper": map[string]any{
			"id": "2612.01234", "title": "A bare paper",
			"publishedAt": published.Format("2006-01-02T15:04:05.000Z"),
			"upvotes":     20,
		},
		"thumbnail": "http://insecure.example/thumb.png",
	}
	servePapers(t, http.StatusOK, paperList(t, e))
	items, err := readPapers(context.Background(), &Fetcher{}, &store.Source{URL: "papers:daily"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("got %d items", len(items))
	}
	it := items[0]
	if it.Title != "A bare paper" || it.By != "" || it.Lede != "" || it.Body != "" || it.Img != "" || it.Date != published.Unix() || it.Likes != 20 {
		t.Errorf("the item: %+v", it)
	}
}

func TestPapersNoSummary(t *testing.T) {
	e := hfEntry("2612.01234", "A paper", 20)
	delete(paperOf(e), "summary")
	delete(paperOf(e), "ai_summary")
	servePapers(t, http.StatusOK, paperList(t, e))
	items, err := readPapers(context.Background(), &Fetcher{}, &store.Source{URL: "papers:daily"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Lede != "" || items[0].Body != "" {
		t.Errorf("the items: %+v", items)
	}
}

func TestPapersLede(t *testing.T) {
	cases := []struct {
		name, summary, lede, body string
	}{
		{"two sentences", "First sentence. Second sentence. Third sentence.", "First sentence. Second sentence.", "First sentence. Second sentence. Third sentence."},
		{"one sentence", "Only one sentence here.", "Only one sentence here.", "Only one sentence here."},
		{"paragraphs joined", "First line.\n\nSecond line.", "First line. Second line.", "First line. Second line."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := hfEntry("2612.01234", "A paper", 20)
			paperOf(e)["summary"] = c.summary
			servePapers(t, http.StatusOK, paperList(t, e))
			items, err := readPapers(context.Background(), &Fetcher{}, &store.Source{URL: "papers:daily"})
			if err != nil {
				t.Fatal(err)
			}
			if len(items) != 1 || items[0].Lede != c.lede || items[0].Body != c.body {
				t.Errorf("lede %q body %q, want %q and %q", items[0].Lede, items[0].Body, c.lede, c.body)
			}
		})
	}
}

func TestPapersLongLedeIsCut(t *testing.T) {
	long := strings.Repeat("word ", 40) + "end. " + strings.Repeat("word ", 40) + "end. Third."
	e := hfEntry("2612.01234", "A paper", 20)
	paperOf(e)["summary"] = long
	servePapers(t, http.StatusOK, paperList(t, e))
	items, err := readPapers(context.Background(), &Fetcher{}, &store.Source{URL: "papers:daily"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("got %d items", len(items))
	}
	if got, want := items[0].Lede, Cut(twoSentences(long), 340); got != want {
		t.Errorf("lede %q, want %q", got, want)
	}
	if !strings.HasSuffix(items[0].Lede, "...") {
		t.Errorf("lede is not cut: %q", items[0].Lede)
	}
}

func TestPapersLeavesOut(t *testing.T) {
	day := func(n int) string { return time.Now().UTC().AddDate(0, 0, -n).Format("2006-01-02T15:04:05.000Z") }
	cases := []struct {
		name string
		set  func(map[string]any)
		keep bool
	}{
		{"too few votes", func(e map[string]any) { paperOf(e)["upvotes"] = 14 }, false},
		{"just enough votes", func(e map[string]any) { paperOf(e)["upvotes"] = 15 }, true},
		{"no id", func(e map[string]any) { paperOf(e)["id"] = "" }, false},
		{"bad id", func(e map[string]any) { paperOf(e)["id"] = "../../x" }, false},
		{"id without dot", func(e map[string]any) { paperOf(e)["id"] = "2612" }, false},
		{"id with letters", func(e map[string]any) { paperOf(e)["id"] = "abc.def" }, false},
		{"no title", func(e map[string]any) { paperOf(e)["title"] = "" }, false},
		{"blank title", func(e map[string]any) { paperOf(e)["title"] = " \n " }, false},
		{"too old", func(e map[string]any) { paperOf(e)["publishedAt"] = day(22) }, false},
		{"recent enough", func(e map[string]any) { paperOf(e)["publishedAt"] = day(20) }, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := hfEntry("2612.01234", "A paper", 20)
			c.set(e)
			servePapers(t, http.StatusOK, paperList(t, e))
			items, err := readPapers(context.Background(), &Fetcher{}, &store.Source{URL: "papers:daily"})
			if err != nil {
				t.Fatal(err)
			}
			if c.keep != (len(items) > 0) {
				t.Errorf("kept %v, want %v: %+v", len(items) > 0, c.keep, items)
			}
		})
	}
}

func TestPapersAtMostTen(t *testing.T) {
	var entries []map[string]any
	for i := 1; i <= 20; i++ {
		entries = append(entries, hfEntry(fmt.Sprintf("2612.%05d", i), fmt.Sprintf("Paper %d", i), int64(i*10)))
	}
	servePapers(t, http.StatusOK, paperList(t, entries...))
	items, err := readPapers(context.Background(), &Fetcher{}, &store.Source{URL: "papers:daily"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 10 {
		t.Fatalf("got %d items", len(items))
	}
	if items[0].Likes != 200 || items[9].Likes != 110 {
		t.Errorf("the votes: %d down to %d", items[0].Likes, items[9].Likes)
	}
	for i := 1; i < len(items); i++ {
		if items[i].Likes > items[i-1].Likes {
			t.Errorf("not sorted at %d: %+v", i, items)
		}
	}
}

func TestPapersErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"empty list", http.StatusOK, `[]`, "no papers came"},
		{"broken json", http.StatusOK, `[`, "papers"},
		{"not json", http.StatusOK, `not json`, "papers"},
		{"status 503", http.StatusServiceUnavailable, `unavailable`, "503"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			servePapers(t, c.status, c.body)
			if _, err := readPapers(context.Background(), &Fetcher{}, &store.Source{URL: "papers:daily"}); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("it said %v, want %q", err, c.want)
			}
		})
	}
}

func TestPapersUsesContext(t *testing.T) {
	servePapers(t, http.StatusOK, paperList(t, hfEntry("2612.01234", "A paper", 20)))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := readPapers(ctx, &Fetcher{}, &store.Source{URL: "papers:daily"}); err == nil {
		t.Error("a cancelled context should fail")
	}
}

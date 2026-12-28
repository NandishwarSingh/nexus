package fetch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

func feedsServer(t *testing.T, h http.Handler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(h)
	wasClient, wasGap := safehttp.Client, gap
	safehttp.Client = srv.Client()
	gap = 0
	t.Cleanup(func() {
		srv.Close()
		safehttp.Client = wasClient
		gap = wasGap
	})
	return srv
}

const pageWithLinks = `<!doctype html>
<html><head>
<link rel="alternate" type="application/rss+xml" title="News &amp; Views" href="/rss.xml">
<link href='../atom.xml' title='Atom &amp; More' type='application/atom+xml' rel='alternate'>
<link rel="alternate" type="application/rss+xml" title="Comments" href="/comments/feed">
<link rel="alternate" type="application/rss+xml" title="Comment feed" href="/other.xml">
<link rel="stylesheet" href="/style.css">
<link rel="alternate" type="text/html" href="/html">
<link rel='alternate' type='application/rss+xml' href='/query?a=1&amp;b=2' title='Fish &amp; Chips'>
</head><body>A page</body></html>`

func TestFeedsFoundOnAPage(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /blog/post", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(pageWithLinks))
	})
	srv := feedsServer(t, mux)
	got, err := (&Fetcher{}).Feeds(context.Background(), srv.URL+"/blog/post")
	if err != nil {
		t.Fatal(err)
	}
	want := []store.Source{
		{Kind: "feed", URL: srv.URL + "/rss.xml", Title: "News & Views"},
		{Kind: "feed", URL: srv.URL + "/atom.xml", Title: "Atom & More"},
		{Kind: "feed", URL: srv.URL + "/query?a=1&b=2", Title: "Fish & Chips"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("feeds:\n got %+v\nwant %+v", got, want)
	}
}

func TestAFeedPageItself(t *testing.T) {
	for _, c := range []struct {
		name string
		body string
		want string
	}{
		{"RSS", `<?xml version="1.0"?>
<rss version="2.0"><channel>
<title>Boat News</title><link>https://example.org</link><description>News</description>
<item><title>One</title><link>https://example.org/1</link><description>Story</description></item>
</channel></rss>`, "Boat News"},
		{"Atom", `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
<title>Atom News</title><id>tag:example.org,2026:feed</id><updated>2026-12-28T00:00:00Z</updated>
<entry><title>One</title><id>tag:example.org,2026:1</id><updated>2026-12-28T00:00:00Z</updated><link href="https://example.org/1"/></entry>
</feed>`, "Atom News"},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := feedsServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/xml")
				_, _ = w.Write([]byte(c.body))
			}))
			got, err := (&Fetcher{}).Feeds(context.Background(), srv.URL+"/feed")
			if err != nil {
				t.Fatal(err)
			}
			want := []store.Source{{Kind: "feed", URL: srv.URL + "/feed", Title: c.want}}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("feeds: got %+v, want %+v", got, want)
			}
		})
	}
}

func TestAPodcastFeed(t *testing.T) {
	srv := feedsServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write([]byte(`<?xml version="1.0"?>
<rss version="2.0"><channel>
<title>Harbour Talks</title><link>https://example.org</link><description>Talk</description>
<item><title>Episode one</title><link>https://example.org/1</link><description>About boats</description>
<enclosure url="https://example.org/1.mp3" type="audio/mpeg" length="1234"/></item>
</channel></rss>`))
	}))
	got, err := (&Fetcher{}).Feeds(context.Background(), srv.URL+"/feed")
	if err != nil {
		t.Fatal(err)
	}
	want := []store.Source{{Kind: "podcast", URL: srv.URL + "/feed", Title: "Harbour Talks"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("feeds: got %+v, want %+v", got, want)
	}
}

func TestAPageWithoutFeeds(t *testing.T) {
	for _, c := range []struct{ name, body string }{
		{"a page with nothing to follow", `<!doctype html><html><head><title>Plain</title></head><body>Hello</body></html>`},
		{"a page with only a stylesheet link", `<!doctype html><html><head><link rel="stylesheet" href="/style.css"></head></html>`},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := feedsServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(c.body))
			}))
			got, err := (&Fetcher{}).Feeds(context.Background(), srv.URL+"/page")
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 0 {
				t.Fatalf("feeds: %+v", got)
			}
		})
	}
}

func TestFeedsServerError(t *testing.T) {
	srv := feedsServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "broken", http.StatusInternalServerError)
	}))
	got, err := (&Fetcher{}).Feeds(context.Background(), srv.URL+"/page")
	if err == nil {
		t.Fatal("a 500 page gave no error")
	}
	var code safehttp.StatusError
	if !errors.As(err, &code) || int(code) != http.StatusInternalServerError {
		t.Fatalf("error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("feeds after an error: %+v", got)
	}
}

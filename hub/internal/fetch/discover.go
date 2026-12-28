package fetch

import (
	"bytes"
	"context"
	"errors"
	"html"
	"net/url"
	"regexp"
	"strings"

	"github.com/mmcdole/gofeed"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

var (
	linkTag   = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	attribute = regexp.MustCompile(`(?is)([a-z-]+)\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	channelID = regexp.MustCompile(`"externalId":"(UC[\w-]{22})"|youtube\.com/(?:channel/|feeds/videos\.xml\?channel_id=)(UC[\w-]{22})`)
)

// Feeds finds what a page publishes that can be followed: the page itself when it is a feed,
// the feeds it names, or the channel behind a page on YouTube.
func (f *Fetcher) Feeds(ctx context.Context, raw string) ([]store.Source, error) {
	f.polite(ctx, raw)
	b, res, err := safehttp.Get(ctx, raw, 6<<20, nil)
	if err != nil {
		return nil, err
	}
	at := res.Request.URL
	if strings.HasSuffix("."+at.Hostname(), ".youtube.com") {
		m := channelID.FindSubmatch(append([]byte(raw+" "), b...))
		if m == nil {
			return nil, errors.New("no channel is behind that page")
		}
		u := "https://www.youtube.com/feeds/videos.xml?channel_id=" + string(m[1]) + string(m[2])
		feed, err := f.parse(ctx, u)
		if err != nil {
			return nil, err
		}
		return []store.Source{{Kind: "youtube", URL: u, Title: feed.Title}}, nil
	}
	if feed, err := gofeed.NewParser().Parse(bytes.NewReader(b)); err == nil {
		return []store.Source{{Kind: kindOf(feed), URL: at.String(), Title: Cut(feed.Title, 80)}}, nil
	}
	var out []store.Source
	for _, tag := range linkTag.FindAll(b, 200) {
		a := map[string]string{}
		for _, m := range attribute.FindAllSubmatch(tag, 12) {
			a[strings.ToLower(string(m[1]))] = html.UnescapeString(string(m[2]) + string(m[3]))
		}
		if !strings.Contains(strings.ToLower(a["rel"]), "alternate") || !strings.Contains(a["type"], "rss") && !strings.Contains(a["type"], "atom") || a["href"] == "" {
			continue
		}
		u, err := at.Parse(a["href"])
		if err != nil || u.Scheme != "https" && u.Scheme != "http" || strings.Contains(strings.ToLower(a["title"]+u.Path), "comment") {
			continue
		}
		out = append(out, store.Source{Kind: "feed", URL: u.String(), Title: Cut(Plain(or(a["title"], at.Hostname())), 80)})
		if len(out) == 6 {
			break
		}
	}
	return out, nil
}

func or(a, b string) string {
	if strings.TrimSpace(a) == "" {
		return b
	}
	return a
}

func kindOf(feed *gofeed.Feed) string {
	for _, i := range feed.Items {
		for _, e := range i.Enclosures {
			if strings.HasPrefix(e.Type, "audio/") {
				return "podcast"
			}
		}
	}
	return "feed"
}

// Try reads a source without keeping anything, to see what it would bring.
func (f *Fetcher) Try(ctx context.Context, s store.Source) ([]store.Item, error) {
	if s.Kind == "reddit" {
		return nil, errors.New("Reddit costs money each time, so it isn't tried")
	}
	read, ok := readers[s.Kind]
	if !ok {
		return nil, errors.New("there is no reader for that kind")
	}
	if _, err := url.Parse(s.URL); err != nil {
		return nil, err
	}
	return read(ctx, f, &s)
}

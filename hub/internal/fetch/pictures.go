package fetch

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/mmcdole/gofeed"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// commonsAPI is the Commons API, separate so tests can point it at a local server.
var commonsAPI = "https://commons.wikimedia.org/w/api.php"

type commonsPage struct {
	Title     string
	Index     int
	ImageInfo []struct {
		Thumb         string `json:"thumburl"`
		Page          string `json:"descriptionurl"`
		Mime          string
		Width, Height int
		Timestamp     time.Time
		Meta          map[string]struct{ Value any } `json:"extmetadata"`
	}
}

// readCommons reads a category of Wikimedia Commons, newest first. The source's address is commons:Category name.
func readCommons(ctx context.Context, f *Fetcher, s *store.Source) ([]store.Item, error) {
	q := url.Values{"action": {"query"}, "format": {"json"}, "generator": {"categorymembers"}, "gcmtitle": {"Category:" + strings.TrimPrefix(s.URL, "commons:")}, "gcmtype": {"file"}, "gcmsort": {"timestamp"}, "gcmdir": {"desc"}, "gcmlimit": {"20"},
		"prop": {"imageinfo"}, "iiprop": {"url|size|mime|extmetadata|timestamp"}, "iiurlwidth": {"1280"}}
	var r struct {
		Query struct {
			Pages map[string]commonsPage
		}
	}
	if err := f.json(ctx, commonsAPI+"?"+q.Encode(), &r); err != nil {
		return nil, err
	}
	return commonsItems(r.Query.Pages), nil
}

// commonsItems turns the pages both Commons readers ask for into items.
func commonsItems(pages map[string]commonsPage) []store.Item {
	list := make([]commonsPage, 0, len(pages))
	for _, p := range pages {
		list = append(list, p)
	}
	slices.SortStableFunc(list, func(a, b commonsPage) int { return cmp.Compare(a.Index, b.Index) })
	var out []store.Item
	for _, p := range list {
		if len(p.ImageInfo) == 0 {
			continue
		}
		i := p.ImageInfo[0]
		get := func(k string) string { return Plain(fmt.Sprint(i.Meta[k].Value)) }
		licence := get("LicenseShortName")
		if !strings.HasPrefix(i.Mime, "image/") || i.Mime == "image/svg+xml" || i.Width < 900 || licence == "" || licence == "<nil>" {
			continue
		}
		name := strings.TrimPrefix(p.Title, "File:")
		if k := strings.LastIndex(name, "."); k > 0 {
			name = name[:k]
		}
		maker := Cut(strings.ReplaceAll(get("Artist"), "\n\n", ", "), 80)
		if maker == "" || maker == "<nil>" {
			maker = "Unknown"
		}
		about := get("ImageDescription")
		if about == "<nil>" {
			about = ""
		}
		out = append(out, store.Item{Kind: "picture", Title: Cut(name, 120), By: maker, Site: "Wikimedia Commons", URL: i.Page, Date: i.Timestamp.Unix(), Body: Cut(about, 1200), Lede: Cut(about, 300), Img: i.Thumb, W: i.Width, H: i.Height, Credit: maker + ", " + licence + ", from Wikimedia Commons"})
	}
	return out
}

func (f *Fetcher) parse(ctx context.Context, u string) (*gofeed.Feed, error) {
	f.polite(ctx, u)
	b, _, err := safehttp.Get(ctx, u, 8<<20, nil)
	if err != nil {
		return nil, err
	}
	return gofeed.NewParser().Parse(bytes.NewReader(b))
}

// readApod reads NASA's picture of the day. The feed only has a small picture, the page has the real one.
func readApod(ctx context.Context, f *Fetcher, s *store.Source) ([]store.Item, error) {
	feed, err := f.parse(ctx, "https://apod.nasa.gov/apod.rss")
	if err != nil {
		return nil, err
	}
	var out []store.Item
	for _, i := range feed.Items {
		if len(out) == 5 {
			break
		}
		f.polite(ctx, i.Link)
		b, _, err := safehttp.Get(ctx, strings.Replace(i.Link, "http://", "https://", 1), 2<<20, nil)
		if err != nil {
			continue
		}
		m := imgTag.FindSubmatch(b)
		if m == nil {
			continue
		}
		it := store.Item{Kind: "picture", Title: Plain(i.Title), By: "NASA", Site: "Astronomy Picture of the Day", URL: i.Link, Date: when(i), Lede: Plain(i.Description), Img: "https://apod.nasa.gov/apod/" + string(m[1]), Credit: "Astronomy Picture of the Day, NASA. The page names who made it"}
		if _, text, ok := strings.Cut(string(b), "Explanation:"); ok {
			it.Body = Cut(strings.ReplaceAll(strings.Join(strings.Fields(Plain(strings.SplitN(text, "<p> <center>", 2)[0])), " "), "\n", " "), 1800)
		}
		out = append(out, it)
	}
	return out, nil
}

func readXkcd(ctx context.Context, f *Fetcher, s *store.Source) ([]store.Item, error) {
	var r struct {
		Num              int
		Title, Img, Alt  string
		Day, Month, Year string
	}
	if err := f.json(ctx, "https://xkcd.com/info.0.json", &r); err != nil {
		return nil, err
	}
	at, _ := time.Parse("2006-1-2", r.Year+"-"+r.Month+"-"+r.Day)
	return []store.Item{{Kind: "comic", Title: r.Title, By: "Randall Munroe", Site: "xkcd", URL: fmt.Sprintf("https://xkcd.com/%d", r.Num), Date: at.Unix(), Body: r.Alt, Lede: r.Alt, Img: r.Img, Credit: "xkcd by Randall Munroe, CC BY-NC 2.5"}}, nil
}

package fetch

import (
	"bytes"
	"context"
	"encoding/xml"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/microcosm-cc/bluemonday"
	"github.com/mmcdole/gofeed"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

var strict = bluemonday.StrictPolicy()
var spaces = regexp.MustCompile(`[ \t\r\f\v]+`)
var breaks = regexp.MustCompile(`(?i)</?p(\s[^>]*)?>|<br\s*/?>|</?div(\s[^>]*)?>|</li>|</h\d>|</tr>|</blockquote>`)
var verbatim = regexp.MustCompile(`(?is)<pre[\s>].*?</pre>`)

// teaser is what sites put at the end of a summary to get a click.
var teaser = regexp.MustCompile(`(?i)\s*(\[?(\.\.\.|…)\]?\s*)?(read more|continue reading|read the full (story|article)|the post .{3,200} appeared first on .{2,80})[\s.…»→]*$`)

// Plain turns a piece of a web page into text, keeping its paragraphs. Line ends in
// a page are only spaces, except in code; in plain text they are kept.
func Plain(s string) string {
	if breaks.MatchString(s) {
		s = verbatim.ReplaceAllStringFunc(s, func(c string) string { return strings.ReplaceAll(c, "\n", "<br>") })
		s = strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
	}
	s = breaks.ReplaceAllString(s, "\n")
	s = html.UnescapeString(strict.Sanitize(s))
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(spaces.ReplaceAllString(l, " ")); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n\n")
}

// Cut shortens text at a word.
func Cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	s = string(r[:n])
	if k := strings.LastIndexAny(s, " \n"); k > n/2 {
		s = s[:k]
	}
	return strings.TrimRight(s, " ,.;:\n") + "..."
}

var imgTag = regexp.MustCompile(`(?i)<img[^>]+src=["']([^"']+)["']`)

func picture(i *gofeed.Item) string {
	if i.Image != nil && i.Image.URL != "" {
		return i.Image.URL
	}
	best, width := "", -1
	for _, k := range []string{"content", "thumbnail"} {
		for _, e := range i.Extensions["media"][k] {
			w, _ := strconv.Atoi(e.Attrs["width"])
			if u := e.Attrs["url"]; u != "" && w > width && !strings.HasPrefix(e.Attrs["type"], "video") && e.Attrs["medium"] != "video" && !strings.Contains(u, "/v/") {
				best, width = u, w
			}
		}
	}
	if best != "" {
		return best
	}
	for _, e := range i.Enclosures {
		if strings.HasPrefix(e.Type, "image/") {
			return e.URL
		}
	}
	if u := extra(i, "Image"); u != "" {
		return u + "&w=800&h=450&c=14"
	}
	if m := imgTag.FindStringSubmatch(i.Content + i.Description); m != nil {
		return html.UnescapeString(m[1])
	}
	return ""
}

// extra reads one of the news search's own fields.
func extra(i *gofeed.Item, name string) string {
	for space, m := range i.Extensions {
		if strings.EqualFold(space, "news") {
			for k, e := range m {
				if strings.EqualFold(k, name) && len(e) > 0 {
					return e[0].Value
				}
			}
		}
	}
	return ""
}

func when(i *gofeed.Item) int64 {
	if i.PublishedParsed != nil {
		return i.PublishedParsed.Unix()
	}
	if i.UpdatedParsed != nil {
		return i.UpdatedParsed.Unix()
	}
	return 0
}

// seconds reads the lengths podcasts give: 3723, 62:03 or 1:02:03.
func seconds(s string) int {
	n := 0
	for _, p := range strings.Split(s, ":") {
		v, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			return 0
		}
		n = n*60 + v
	}
	return n
}

const keep = 40 * 24 * time.Hour

func readFeed(ctx context.Context, f *Fetcher, s *store.Source) ([]store.Item, error) {
	f.polite(ctx, s.URL)
	b, res, err := safehttp.Get(ctx, s.URL, 12<<20, map[string]string{"If-None-Match": s.ETag, "If-Modified-Since": s.Modified, "Accept": "application/atom+xml, application/rss+xml, application/xml;q=0.9, */*;q=0.5"})
	if err != nil || b == nil {
		return nil, err
	}
	s.ETag, s.Modified = res.Header.Get("ETag"), res.Header.Get("Last-Modified")
	if s.Kind == "youtube" {
		return parseYouTube(b, s)
	}
	feed, err := gofeed.NewParser().Parse(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	if s.Title == "" {
		s.Title = feed.Title
	}
	return feedItems(feed, s), nil
}

func feedItems(feed *gofeed.Feed, s *store.Source) []store.Item {
	var out []store.Item
	most := 25
	if s.Kind == "podcast" || s.Kind == "releases" {
		most = 4
		if s.Must != "" || s.Never != "" {
			// Only some of these will do, so it takes more of them to choose from.
			most = 15
		}
	}
	for _, i := range feed.Items {
		if len(out) == most {
			break
		}
		at := when(i)
		if s.Kind == "feed" && at > 0 && time.Since(time.Unix(at, 0)) > keep {
			continue
		}
		text := Plain(i.Description)
		if text == "" {
			text = Plain(i.Content)
		}
		name, link := s.Title, i.Link
		if u, err := url.Parse(link); err == nil && strings.HasSuffix(u.Host, "bing.com") {
			// A news search wraps every address in one of its own and names the paper beside it.
			if v := u.Query().Get("url"); v != "" {
				link = v
			}
			if v := extra(i, "Source"); v != "" {
				name = v
			}
		}
		it := store.Item{Kind: "article", Title: Plain(i.Title), By: name, Site: name, URL: link, Date: at, Lede: Cut(teaser.ReplaceAllString(text, ""), 340), Img: picture(i)}
		if len(i.Authors) > 0 && i.Authors[0].Name != "" {
			it.By = Cut(Plain(i.Authors[0].Name), 60)
		}
		if s.Kind == "podcast" {
			it.Kind, it.By = "podcast", s.Title
			for _, e := range i.Enclosures {
				if strings.HasPrefix(e.Type, "audio") {
					it.Src = e.URL
				}
			}
			if it.Src == "" {
				continue
			}
			if i.ITunesExt != nil {
				it.Len = seconds(i.ITunesExt.Duration)
				if i.ITunesExt.Image != "" {
					it.Img = i.ITunesExt.Image
				}
			}
			if it.Img == "" && feed.Image != nil {
				it.Img = feed.Image.URL
			}
			if it.URL == "" {
				it.URL = it.Src
			}
			it.Body = Cut(text, 3000)
		}
		if it.Img == "" {
			it.Img = s.Img
		}
		if u, err := url.Parse(s.URL); err == nil && it.Img != "" {
			if v, err := u.Parse(it.Img); err == nil {
				it.Img = v.String()
			}
		}
		out = append(out, it)
	}
	return out
}

type ytFeed struct {
	Title   string `xml:"title"`
	Entries []struct {
		ID        string    `xml:"http://www.youtube.com/xml/schemas/2015 videoId"`
		Title     string    `xml:"title"`
		Published time.Time `xml:"published"`
		Author    string    `xml:"author>name"`
		Link      struct {
			Href string `xml:"href,attr"`
		} `xml:"link"`
		Group struct {
			Description string `xml:"http://search.yahoo.com/mrss/ description"`
			Community   struct {
				Stats struct {
					Views int64 `xml:"views,attr"`
				} `xml:"http://search.yahoo.com/mrss/ statistics"`
				Rating struct {
					Count int64 `xml:"count,attr"`
				} `xml:"http://search.yahoo.com/mrss/ starRating"`
			} `xml:"http://search.yahoo.com/mrss/ community"`
		} `xml:"http://search.yahoo.com/mrss/ group"`
	} `xml:"entry"`
}

func parseYouTube(b []byte, s *store.Source) ([]store.Item, error) {
	var y ytFeed
	if err := xml.Unmarshal(b, &y); err != nil {
		return nil, err
	}
	if s.Title == "" {
		s.Title = y.Title
	}
	var out []store.Item
	for _, e := range y.Entries {
		// Shorts have their own address. They are vertical, so they only go to the page that scrolls,
		// and a song's short is only a piece of the song.
		short := strings.Contains(e.Link.Href, "/shorts/")
		if e.ID == "" || short && s.Img == "song" {
			continue
		}
		it := store.Item{Kind: "video", Title: e.Title, By: strings.TrimSuffix(e.Author, " - Topic"), Site: "YouTube", URL: "https://youtube.com/watch?v=" + e.ID, YT: e.ID, Date: e.Published.Unix(),
			Img: "https://i.ytimg.com/vi/" + e.ID + "/hq720.jpg", W: 1280, H: 720, Views: e.Group.Community.Stats.Views, Likes: e.Group.Community.Rating.Count, Lede: Cut(Plain(e.Group.Description), 340), Body: Cut(Plain(e.Group.Description), 2500)}
		if s.Img == "song" {
			it.Kind = "song"
		}
		if short {
			it.Kind, it.URL, it.Img, it.W, it.H = "short", "https://youtube.com/shorts/"+e.ID, "https://i.ytimg.com/vi/"+e.ID+"/oardefault.jpg", 1080, 1920
		}
		out = append(out, it)
	}
	return out, nil
}

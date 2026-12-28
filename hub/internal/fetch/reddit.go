package fetch

import (
	"cmp"
	"context"
	"fmt"
	"html"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// Reddit itself turns programs away, so its posts come from the public archives.
// They copy a post minutes after it's written, so scores are read again a day later.
var archives = []string{
	"https://arctic-shift.photon-reddit.com/api/posts/search?limit=100&sort=desc&subreddit=%s&after=%d&before=%d",
	"https://api.pullpush.io/reddit/search/submission/?size=100&sort=desc&subreddit=%s&after=%d&before=%d",
}

type redditPost struct {
	ID, Title, Author, Selftext, URL, Permalink string
	Score                                       int64
	Comments                                    int     `json:"num_comments"`
	Created                                     float64 `json:"created_utc"`
	Over18                                      bool    `json:"over_18"`
	Stickied, Spoiler                           bool
	Removed                                     string `json:"removed_by_category"`
	Preview                                     struct {
		Images []struct {
			Source struct {
				URL           string
				Width, Height int
			}
		}
	}
}

// readReddit reads the best posts of a community from the last few days. The source's address is https://reddit.com/r/name.
func readReddit(ctx context.Context, f *Fetcher, s *store.Source) ([]store.Item, error) {
	name := s.URL[strings.LastIndex(s.URL, "/")+1:]
	now := time.Now()
	var posts []redditPost
	var last error
	for _, a := range archives {
		var r struct {
			Data  []redditPost
			Error any
		}
		if last = f.json(ctx, fmt.Sprintf(a, url.QueryEscape(name), now.Add(-7*24*time.Hour).Unix(), now.Add(-20*time.Hour).Unix()), &r); last == nil && len(r.Data) > 0 {
			posts = r.Data
			break
		}
	}
	if len(posts) == 0 {
		return nil, cmp.Or(last, fmt.Errorf("the archives have nothing new from r/%s", name))
	}
	slices.SortFunc(posts, func(a, b redditPost) int {
		return cmp.Compare(b.Score+int64(2*b.Comments), a.Score+int64(2*a.Comments))
	})
	if s.Title == "" {
		s.Title = "r/" + name
	}
	var out []store.Item
	for _, p := range posts {
		if len(out) == 6 {
			break
		}
		if p.Over18 || p.Stickied || p.Spoiler || p.Removed != "" || p.Selftext == "[removed]" || p.Selftext == "[deleted]" || p.Author == "[deleted]" {
			continue
		}
		it := store.Item{Kind: "post", Net: "Reddit", Site: "Reddit", Who: "r/" + name, At: "u/" + p.Author, By: "r/" + name, Title: html.UnescapeString(p.Title), Body: Cut(html.UnescapeString(p.Selftext), 5000), Lede: Cut(html.UnescapeString(p.Selftext), 340), URL: "https://reddit.com/r/" + name + "/comments/" + p.ID, Date: int64(p.Created), Likes: p.Score}
		if isPicture(p.URL) {
			it.Img = p.URL
		} else if len(p.Preview.Images) > 0 {
			g := p.Preview.Images[0].Source
			it.Img, it.W, it.H = html.UnescapeString(g.URL), g.Width, g.Height
		}
		if it.Img == "" && len(it.Body) < 200 {
			continue
		}
		out = append(out, it)
	}
	return out, nil
}

// readRadio keeps one card for a station. The source's address is the stream itself.
func readRadio(ctx context.Context, f *Fetcher, s *store.Source) ([]store.Item, error) {
	name, by, _ := strings.Cut(s.Title, " | ")
	return []store.Item{{Kind: "radio", Title: name, By: cmp.Or(by, "Live radio"), Site: name, URL: s.URL, Src: s.URL, Img: s.Img, Date: time.Now().Unix(), Kept: true}}, nil
}

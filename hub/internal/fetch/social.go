package fetch

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

func (f *Fetcher) json(ctx context.Context, u string, v any) error {
	f.polite(ctx, u)
	b, _, err := safehttp.Get(ctx, u, 8<<20, map[string]string{"Accept": "application/json"})
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// first gives a post a short title: its first line.
func first(text string) string { return Cut(strings.SplitN(strings.TrimSpace(text), "\n", 2)[0], 110) }

// readBluesky reads one person's posts. The source's address is bluesky:handle.
func readBluesky(ctx context.Context, f *Fetcher, s *store.Source) ([]store.Item, error) {
	h := strings.TrimPrefix(s.URL, "bluesky:")
	var r struct {
		Feed []struct {
			Reason json.RawMessage `json:"reason"`
			Post   struct {
				URI    string `json:"uri"`
				Author struct{ Handle, DisplayName, Avatar string }
				Record struct {
					Text      string
					CreatedAt time.Time
				}
				LikeCount int64
				Embed     struct {
					Images []struct {
						Fullsize    string
						AspectRatio struct{ Width, Height int }
					}
					External struct{ Thumb, Title, URI string }
				}
			}
		}
	}
	if err := f.json(ctx, "https://public.api.bsky.app/xrpc/app.bsky.feed.getAuthorFeed?limit=20&filter=posts_no_replies&actor="+url.QueryEscape(h), &r); err != nil {
		return nil, err
	}
	var out []store.Item
	for _, e := range r.Feed {
		p := e.Post
		if len(e.Reason) > 0 || strings.TrimSpace(p.Record.Text) == "" {
			continue
		}
		id := p.URI[strings.LastIndex(p.URI, "/")+1:]
		it := store.Item{Kind: "post", Net: "Bluesky", Site: "Bluesky", Who: p.Author.DisplayName, At: "@" + p.Author.Handle, Av: p.Author.Avatar, By: p.Author.DisplayName, Title: first(p.Record.Text), Body: p.Record.Text, Lede: Cut(p.Record.Text, 500), URL: "https://bsky.app/profile/" + p.Author.Handle + "/post/" + id, Date: p.Record.CreatedAt.Unix(), Likes: p.LikeCount}
		if len(p.Embed.Images) > 0 {
			g := p.Embed.Images[0]
			it.Img, it.W, it.H = g.Fullsize, g.AspectRatio.Width, g.AspectRatio.Height
		} else if p.Embed.External.Thumb != "" {
			it.Img, it.W, it.H = p.Embed.External.Thumb, 1200, 630
		} else {
			continue
		}
		out = append(out, it)
	}
	return out, nil
}

// readMastodon reads a hashtag. The source's address is https://server/tags/name.
func readMastodon(ctx context.Context, f *Fetcher, s *store.Source) ([]store.Item, error) {
	u, err := url.Parse(s.URL)
	if err != nil {
		return nil, err
	}
	tag := u.Path[strings.LastIndex(u.Path, "/")+1:]
	var r []struct {
		URL, Content string
		CreatedAt    time.Time `json:"created_at"`
		Sensitive    bool
		Reblogs      int64 `json:"reblogs_count"`
		Favourites   int64 `json:"favourites_count"`
		Language     string
		Account      struct {
			Acct, Avatar string
			Name         string `json:"display_name"`
			Bot          bool
		}
		Media []struct {
			Type string
			URL  string
			Meta struct {
				Original struct{ Width, Height int }
			}
		} `json:"media_attachments"`
		Card *struct{ Image, Title string }
	}
	if err := f.json(ctx, "https://"+u.Host+"/api/v1/timelines/tag/"+url.PathEscape(tag)+"?limit=40", &r); err != nil {
		return nil, err
	}
	var out []store.Item
	for _, p := range r {
		// A tag is open to everyone, so only posts other people liked get through.
		if p.Sensitive || p.Account.Bot || p.Favourites+p.Reblogs < 5 || (p.Language != "" && p.Language != "en" && p.Language != "hi" && p.Language != "pa") {
			continue
		}
		text := strings.ReplaceAll(Plain(p.Content), "\n\n", "\n")
		it := store.Item{Kind: "post", Net: "Mastodon", Site: "Mastodon", Who: p.Account.Name, At: "@" + p.Account.Acct, Av: p.Account.Avatar, By: p.Account.Name, Title: first(text), Body: text, Lede: Cut(text, 500), URL: p.URL, Date: p.CreatedAt.Unix(), Likes: p.Favourites}
		if it.Who == "" {
			it.Who = p.Account.Acct
		}
		for _, m := range p.Media {
			if m.Type == "image" {
				it.Img, it.W, it.H = m.URL, m.Meta.Original.Width, m.Meta.Original.Height
				break
			}
		}
		if it.Img == "" && p.Card != nil {
			it.Img, it.W, it.H = p.Card.Image, 1200, 630
		}
		if it.Img == "" || text == "" {
			continue
		}
		out = append(out, it)
	}
	return out, nil
}

// readLemmy reads a community. The source's address is https://server/c/name.
func readLemmy(ctx context.Context, f *Fetcher, s *store.Source) ([]store.Item, error) {
	u, err := url.Parse(s.URL)
	if err != nil {
		return nil, err
	}
	api := "https://" + u.Host + "/api/v3/"
	var r struct {
		Posts []struct {
			Post struct {
				ID                     int
				Name, Body, URL, ApID  string
				Thumb                  string `json:"thumbnail_url"`
				NSFW, Removed, Deleted bool
				Published              time.Time
			}
			Creator   struct{ Name, Avatar string }
			Community struct{ Name string }
			Counts    struct{ Score, Comments int64 }
		}
	}
	name := strings.TrimPrefix(u.Path, "/c/")
	if err := f.json(ctx, api+"post/list?sort=TopWeek&limit=15&community_name="+url.QueryEscape(name), &r); err != nil {
		return nil, err
	}
	var out []store.Item
	for _, p := range r.Posts {
		img := p.Post.Thumb
		if img == "" && isPicture(p.Post.URL) {
			img = p.Post.URL
		}
		if p.Post.NSFW || p.Post.Removed || p.Post.Deleted || img == "" || p.Counts.Score < 20 {
			continue
		}
		it := store.Item{Kind: "post", Net: "Lemmy", Site: "Lemmy", Who: p.Creator.Name, At: "c/" + p.Community.Name, Av: p.Creator.Avatar, By: p.Creator.Name, Title: p.Post.Name, Body: Plain(p.Post.Body), URL: fmt.Sprintf("https://%s/post/%d", u.Host, p.Post.ID), Date: p.Post.Published.Unix(), Likes: p.Counts.Score, Img: img}
		it.Lede = Cut(it.Body, 340)
		if p.Counts.Comments > 0 {
			it.Comments = f.lemmyComments(ctx, api, p.Post.ID)
		}
		out = append(out, it)
	}
	return out, nil
}

func (f *Fetcher) lemmyComments(ctx context.Context, api string, id int) []store.Comment {
	var r struct {
		Comments []struct {
			Comment struct {
				Content          string
				Removed, Deleted bool
			}
			Creator struct{ Name string }
			Counts  struct{ Score int }
		}
	}
	if f.json(ctx, fmt.Sprintf("%scomment/list?post_id=%d&sort=Top&limit=12&max_depth=1", api, id), &r) != nil {
		return nil
	}
	var out []store.Comment
	for _, c := range r.Comments {
		if t := Plain(c.Comment.Content); t != "" && !c.Comment.Removed && !c.Comment.Deleted && len(out) < 8 {
			out = append(out, store.Comment{Who: c.Creator.Name, Text: Cut(t, 700), Up: c.Counts.Score})
		}
	}
	return out
}

func isPicture(u string) bool {
	u = strings.ToLower(strings.SplitN(u, "?", 2)[0])
	return strings.HasSuffix(u, ".jpg") || strings.HasSuffix(u, ".jpeg") || strings.HasSuffix(u, ".png") || strings.HasSuffix(u, ".webp") || strings.HasSuffix(u, ".gif")
}

// readHackerNews reads the front page with its top comments. The source's address is hn:words, or hn: for all of it.
func readHackerNews(ctx context.Context, f *Fetcher, s *store.Source) ([]store.Item, error) {
	q := strings.TrimPrefix(s.URL, "hn:")
	u := "https://hn.algolia.com/api/v1/search?tags=front_page&hitsPerPage=30"
	if q != "" {
		u = fmt.Sprintf("https://hn.algolia.com/api/v1/search_by_date?tags=story&hitsPerPage=20&numericFilters=points%%3E60,created_at_i%%3E%d&query=%s", time.Now().Add(-keep).Unix(), url.QueryEscape(q))
	}
	var r struct {
		Hits []struct {
			ObjectID, Title, URL, Author string
			Points                       int64
			Comments                     int   `json:"num_comments"`
			At                           int64 `json:"created_at_i"`
		}
	}
	if err := f.json(ctx, u, &r); err != nil {
		return nil, err
	}
	var out []store.Item
	for _, h := range r.Hits {
		if h.URL == "" || h.Points < 60 {
			continue
		}
		site := h.URL
		if p, err := url.Parse(h.URL); err == nil {
			site = strings.TrimPrefix(p.Host, "www.")
		}
		out = append(out, store.Item{Kind: "article", Title: h.Title, By: site, Site: site, URL: h.URL, Date: h.At, Likes: h.Points, Comments: f.hnComments(ctx, h.ObjectID)})
	}
	return out, nil
}

func (f *Fetcher) hnComments(ctx context.Context, id string) []store.Comment {
	var r struct {
		Children []struct{ Author, Text string }
	}
	if f.json(ctx, "https://hn.algolia.com/api/v1/items/"+id, &r) != nil {
		return nil
	}
	var out []store.Comment
	for _, c := range r.Children {
		if t := Plain(c.Text); len(t) > 40 && len(out) < 6 {
			out = append(out, store.Comment{Who: c.Author, Text: Cut(t, 700)})
		}
	}
	return out
}

var (
	tgPost  = regexp.MustCompile(`(?s)<div class="tgme_widget_message[^"]*"[^>]*data-post="([^"]+)".*?(?:<a class="tgme_widget_message_date"|$)[^>]*>(?:<time[^>]*datetime="([^"]+)")?`)
	tgText  = regexp.MustCompile(`(?s)<div class="tgme_widget_message_text[^>]*>(.*?)</div>`)
	tgPhoto = regexp.MustCompile(`(?:tgme_widget_message_photo_wrap|link_preview_(?:right_)?image)[^>]*background-image:url\('([^']+)'\)`)
	tgName  = regexp.MustCompile(`<meta property="og:title" content="([^"]*)"`)
	tgFace  = regexp.MustCompile(`<meta property="og:image" content="([^"]*)"`)
)

// readTelegram reads a public channel's web page. The source's address is https://t.me/s/name.
func readTelegram(ctx context.Context, f *Fetcher, s *store.Source) ([]store.Item, error) {
	f.polite(ctx, s.URL)
	b, _, err := safehttp.Get(ctx, s.URL, 6<<20, nil)
	if err != nil {
		return nil, err
	}
	page := string(b)
	grab := func(r *regexp.Regexp) string {
		if m := r.FindStringSubmatch(page); m != nil {
			return html.UnescapeString(m[1])
		}
		return ""
	}
	name, face := grab(tgName), grab(tgFace)
	var out []store.Item
	for _, m := range tgPost.FindAllStringSubmatch(page, -1) {
		t, g := tgText.FindStringSubmatch(m[0]), tgPhoto.FindStringSubmatch(m[0])
		if t == nil || g == nil {
			continue
		}
		at, _ := time.Parse(time.RFC3339, m[2])
		text := Plain(t[1])
		out = append(out, store.Item{Kind: "post", Net: "Telegram", Site: "Telegram", Who: name, At: "@" + strings.SplitN(m[1], "/", 2)[0], Av: face, By: name, Title: first(text), Body: text, Lede: Cut(text, 500), URL: "https://t.me/" + m[1], Date: at.Unix(), Img: g[1]})
	}
	return out, nil
}

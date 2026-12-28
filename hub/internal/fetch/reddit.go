package fetch

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// Reddit lets a program in only with a key its owner asked for. Without one its posts come from a
// public archive, which has them once their scores have settled, on the days it is up.
var (
	redditSignIn = "https://www.reddit.com/api/v1/access_token"
	redditAPI    = "https://oauth.reddit.com"
	archive      = "https://arctic-shift.photon-reddit.com/api/posts/search?limit=100&sort=desc&subreddit=%s&after=%d&before=%d"
)

const mostPosts = 8 // of one community at a time. The door looks at them after that

// Reddit is the owner's own key. It only reads, and only what anyone can see.
type Reddit struct {
	// File holds the key as lines: id=, secret= and user=. It can be put there while the hub runs.
	File string

	mu     sync.Mutex
	seen   time.Time
	agent  string
	token  string
	expiry time.Time
}

func (r *Reddit) has() bool {
	if r == nil || r.File == "" {
		return false
	}
	_, err := os.Stat(r.File)
	return err == nil
}

// fresh says whether there is a key that wasn't there, or was another one, the last time.
func (r *Reddit) fresh() bool {
	if !r.has() {
		return false
	}
	i, err := os.Stat(r.File)
	if err != nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if i.ModTime().Equal(r.seen) {
		return false
	}
	r.seen, r.token = i.ModTime(), ""
	return true
}

func (r *Reddit) signIn(ctx context.Context) (token, agent string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.token != "" && time.Now().Before(r.expiry) {
		return r.token, r.agent, nil
	}
	b, err := os.ReadFile(r.File)
	if err != nil {
		return "", "", errors.New("the file with the Reddit key can't be read")
	}
	k := map[string]string{}
	for _, l := range strings.Split(string(b), "\n") {
		if name, v, ok := strings.Cut(l, "="); ok {
			k[strings.TrimSpace(name)] = strings.TrimSpace(v)
		}
	}
	if k["id"] == "" || k["secret"] == "" {
		return "", "", errors.New("the Reddit key isn't complete")
	}
	// Reddit asks every program to say what it is and whose.
	r.agent = "linux:nexus-reader:1.0"
	if k["user"] != "" {
		r.agent += " (by /u/" + k["user"] + ")"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, redditSignIn, strings.NewReader("grant_type=client_credentials"))
	if err != nil {
		return "", "", err
	}
	req.SetBasicAuth(k["id"], k["secret"])
	b, _, err = safehttp.Do(req, 64<<10, map[string]string{"User-Agent": r.agent, "Content-Type": "application/x-www-form-urlencoded"})
	if err != nil {
		return "", "", fmt.Errorf("Reddit didn't take the key: %w", err)
	}
	var a struct {
		Token string `json:"access_token"`
		Lasts int    `json:"expires_in"`
	}
	if err := json.Unmarshal(b, &a); err != nil || a.Token == "" {
		return "", "", errors.New("Reddit didn't take the key")
	}
	r.token, r.expiry = a.Token, time.Now().Add(time.Duration(a.Lasts)*time.Second-time.Minute)
	return r.token, r.agent, nil
}

func (r *Reddit) get(ctx context.Context, f *Fetcher, path string, v any) error {
	token, agent, err := r.signIn(ctx)
	if err != nil {
		return err
	}
	f.polite(ctx, redditAPI)
	b, _, err := safehttp.Get(ctx, redditAPI+path, 8<<20, map[string]string{"Authorization": "Bearer " + token, "User-Agent": agent, "Accept": "application/json"})
	if err != nil {
		if code := safehttp.StatusError(0); errors.As(err, &code) && code == http.StatusUnauthorized {
			r.mu.Lock()
			r.token = ""
			r.mu.Unlock()
		}
		return err
	}
	return json.Unmarshal(b, v)
}

type redditPost struct {
	ID, Title, Author, Selftext, URL string
	HTML                             string `json:"selftext_html"`
	Score                            int64
	Comments                         int     `json:"num_comments"`
	Created                          float64 `json:"created_utc"`
	Over18                           bool    `json:"over_18"`
	Stickied, Spoiler                bool
	Removed                          string `json:"removed_by_category"`
	Preview                          struct {
		Images []struct {
			Source struct {
				URL           string
				Width, Height int
			}
		}
	}
	Gallery struct {
		Items []struct {
			ID string `json:"media_id"`
		}
	} `json:"gallery_data"`
	Media map[string]struct {
		S struct {
			U    string
			X, Y int
		}
	} `json:"media_metadata"`
	From []redditPost `json:"crosspost_parent_list"`
}

// picture is the post's own picture, the first of several, or the one it passes on.
func (p redditPost) picture() (string, int, int) {
	if len(p.Gallery.Items) > 0 {
		if g := p.Media[p.Gallery.Items[0].ID].S; g.U != "" {
			return html.UnescapeString(g.U), g.X, g.Y
		}
	}
	w, h := 0, 0
	if len(p.Preview.Images) > 0 {
		g := p.Preview.Images[0].Source
		if !isPicture(p.URL) && g.URL != "" {
			return html.UnescapeString(g.URL), g.Width, g.Height
		}
		w, h = g.Width, g.Height
	}
	if isPicture(p.URL) {
		return p.URL, w, h
	}
	if len(p.From) > 0 {
		p.From[0].From = nil
		return p.From[0].picture()
	}
	return "", 0, 0
}

// readReddit reads the best posts of a community from the last week. The source's address is https://reddit.com/r/name.
func readReddit(ctx context.Context, f *Fetcher, s *store.Source) ([]store.Item, error) {
	name := s.URL[strings.LastIndex(s.URL, "/")+1:]
	var posts []redditPost
	if f.Reddit.has() {
		var r struct {
			Data struct {
				Children []struct{ Data redditPost }
			}
		}
		if err := f.Reddit.get(ctx, f, "/r/"+url.PathEscape(name)+"/top?t=week&limit=50&raw_json=1", &r); err != nil {
			return nil, err
		}
		for _, c := range r.Data.Children {
			posts = append(posts, c.Data)
		}
	} else {
		var r struct{ Data []redditPost }
		now := time.Now()
		if err := f.json(ctx, fmt.Sprintf(archive, url.QueryEscape(name), now.Add(-7*24*time.Hour).Unix(), now.Add(-20*time.Hour).Unix()), &r); err != nil {
			return nil, fmt.Errorf("Reddit needs a key, and the archive that stands in for it doesn't answer: %w", err)
		}
		posts = r.Data
	}
	if len(posts) == 0 {
		return nil, fmt.Errorf("there is nothing new from r/%s", name)
	}
	slices.SortFunc(posts, func(a, b redditPost) int {
		return cmp.Compare(b.Score+int64(2*b.Comments), a.Score+int64(2*a.Comments))
	})
	if s.Title == "" {
		s.Title = "r/" + name
	}
	var out []store.Item
	for _, p := range posts {
		if len(out) == mostPosts {
			break
		}
		if p.Over18 || p.Stickied || p.Spoiler || p.Removed != "" || p.Selftext == "[removed]" || p.Selftext == "[deleted]" || p.Author == "[deleted]" {
			continue
		}
		text := html.UnescapeString(p.Selftext)
		if p.HTML != "" {
			text = Plain(p.HTML)
		}
		it := store.Item{Kind: "post", Net: "Reddit", Site: "Reddit", Who: "r/" + name, At: "u/" + p.Author, By: "r/" + name, Title: html.UnescapeString(p.Title), Body: Cut(text, 5000), Lede: Cut(text, 340), URL: "https://reddit.com/r/" + name + "/comments/" + p.ID, Date: int64(p.Created), Likes: p.Score}
		it.Img, it.W, it.H = p.picture()
		if it.Img == "" && len(it.Body) < 200 {
			continue
		}
		if p.Comments > 0 && f.Reddit.has() {
			it.Comments = f.redditComments(ctx, p.ID)
		}
		out = append(out, it)
	}
	return out, nil
}

func (f *Fetcher) redditComments(ctx context.Context, id string) []store.Comment {
	var r []struct {
		Data struct {
			Children []struct {
				Kind string
				Data struct {
					Author, Body string
					HTML         string `json:"body_html"`
					Score        int
					Stickied     bool
				}
			}
		}
	}
	if f.Reddit.get(ctx, f, "/comments/"+url.PathEscape(id)+"?sort=top&depth=1&limit=15&raw_json=1", &r) != nil || len(r) < 2 {
		return nil
	}
	var out []store.Comment
	for _, c := range r[1].Data.Children {
		d := c.Data
		if c.Kind != "t1" || d.Stickied || d.Author == "AutoModerator" || d.Body == "[removed]" || d.Body == "[deleted]" || len(out) == mostPosts {
			continue
		}
		if t := Plain(cmp.Or(d.HTML, d.Body)); t != "" {
			out = append(out, store.Comment{Who: d.Author, Text: Cut(t, 700), Up: d.Score})
		}
	}
	return out
}

// readRadio keeps one card for a station. The source's address is the stream itself.
func readRadio(ctx context.Context, f *Fetcher, s *store.Source) ([]store.Item, error) {
	name, by, _ := strings.Cut(s.Title, " | ")
	return []store.Item{{Kind: "radio", Title: name, By: cmp.Or(by, "Live radio"), Site: name, URL: s.URL, Src: s.URL, Img: s.Img, Date: time.Now().Unix(), Kept: true}}, nil
}

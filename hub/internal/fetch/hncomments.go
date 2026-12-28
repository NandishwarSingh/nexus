package fetch

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/net/html"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// hnBestComments is the page of comments HN's own ranking likes best.
var hnBestComments = "https://news.ycombinator.com/bestcomments"

var politics = regexp.MustCompile(`(?i)\b(?:trump|biden|election|israel|gaza|ukraine|russia|congress|senate|immigration)\b`)

const (
	hnCommentLeast = 280
	hnCommentMost  = 6000
	hnCommentItems = 10
)

// readHNComments reads the best comments on Hacker News, one per story.
func readHNComments(ctx context.Context, f *Fetcher, s *store.Source) ([]store.Item, error) {
	f.polite(ctx, hnBestComments)
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("best comments: %w", err)
	}
	b, _, err := safehttp.Get(ctx, hnBestComments, 2<<20, map[string]string{"Accept": "text/html"})
	if err != nil {
		return nil, fmt.Errorf("best comments: %w", err)
	}
	rows, err := hnRows(b)
	if err != nil {
		return nil, fmt.Errorf("best comments: %w", err)
	}
	if len(rows) == 0 {
		return nil, errors.New("nothing came from Hacker News")
	}
	var out []store.Item
	stories := map[string]bool{}
	for _, row := range rows {
		it, story, ok := hnComment(row)
		if !ok || stories[story] {
			continue
		}
		stories[story] = true
		out = append(out, it)
		if len(out) == hnCommentItems {
			break
		}
	}
	return out, nil
}

// hnRows finds the comment rows, wrapping a bare row in a table the way a browser would.
func hnRows(b []byte) ([]*html.Node, error) {
	doc, err := html.Parse(strings.NewReader(string(b)))
	if err != nil {
		return nil, err
	}
	rows := findNodes(doc, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "tr" && classOf(n, "athing")
	})
	if len(rows) == 0 {
		wrapped, err := html.Parse(strings.NewReader("<table><tbody>" + string(b) + "</tbody></table>"))
		if err != nil {
			return nil, err
		}
		rows = findNodes(wrapped, func(n *html.Node) bool {
			return n.Type == html.ElementNode && n.Data == "tr" && classOf(n, "athing")
		})
	}
	return rows, nil
}

// hnComment reads one row, giving its item and the story it belongs to.
func hnComment(row *html.Node) (store.Item, string, bool) {
	head := findNode(row, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "span" && classOf(n, "comhead")
	})
	if head == nil {
		return store.Item{}, "", false
	}
	user := ""
	for _, a := range findNodes(head, func(n *html.Node) bool { return n.Type == html.ElementNode && n.Data == "a" }) {
		if strings.HasPrefix(attrOf(a, "href"), "user?id=") {
			user = strings.TrimSpace(nodeText(a))
			break
		}
	}
	age := findNode(head, func(n *html.Node) bool { return n.Type == html.ElementNode && n.Data == "span" && classOf(n, "age") })
	if user == "" || age == nil {
		return store.Item{}, "", false
	}
	date, ok := hnDate(attrOf(age, "title"))
	if !ok {
		return store.Item{}, "", false
	}
	id := attrOf(row, "id")
	if id == "" {
		id = itemID(age)
	}
	if id == "" {
		return store.Item{}, "", false
	}
	story, storyID := "", ""
	on := findNode(head, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "span" && classOf(n, "onstory")
	})
	if on != nil {
		if a := findNode(on, func(n *html.Node) bool { return n.Type == html.ElementNode && n.Data == "a" }); a != nil {
			story = strings.TrimSpace(attrOf(a, "title"))
			if story == "" {
				story = strings.TrimSpace(nodeText(a))
			}
			storyID = itemID(a)
		}
	}
	if story == "" || storyID == "" || politics.MatchString(story) {
		return store.Item{}, "", false
	}
	text := findNode(row, func(n *html.Node) bool {
		return n.Type == html.ElementNode && n.Data == "div" && classOf(n, "commtext")
	})
	if text == nil {
		return store.Item{}, "", false
	}
	rewriteLinks(text)
	var buf strings.Builder
	for c := text.FirstChild; c != nil; c = c.NextSibling {
		if err := html.Render(&buf, c); err != nil {
			return store.Item{}, "", false
		}
	}
	body := Plain(buf.String())
	if body == "" {
		return store.Item{}, "", false
	}
	letters := 0
	for _, r := range body {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	if letters < hnCommentLeast || letters > hnCommentMost {
		return store.Item{}, "", false
	}
	lines, quoted := 0, 0
	for _, l := range strings.Split(body, "\n") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		lines++
		if strings.HasPrefix(l, ">") {
			quoted++
		}
	}
	if lines > 0 && quoted*2 > lines {
		return store.Item{}, "", false
	}
	it := store.Item{Kind: "post", Net: "Hacker News", Site: "Hacker News", By: "Hacker News", At: user,
		Title: Cut(user+" on "+story, 160), URL: "https://news.ycombinator.com/item?id=" + id, Date: date, Lede: Cut(body, 300), Body: body}
	return it, storyID, true
}

// rewriteLinks shows the whole address a link points at instead of HN's shortened words.
func rewriteLinks(n *html.Node) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type == html.ElementNode && c.Data == "a" && attrOf(c, "href") != "" {
			link := &html.Node{Type: html.TextNode, Data: attrOf(c, "href")}
			n.RemoveChild(c)
			n.InsertBefore(link, next)
		} else {
			rewriteLinks(c)
		}
		c = next
	}
}

// hnDate reads the age title, with or without the seconds since 1970 after it.
func hnDate(s string) (int64, bool) {
	for _, part := range strings.Fields(s) {
		if t, err := time.Parse("2006-01-02T15:04:05", part); err == nil {
			return t.UTC().Unix(), true
		}
		if t, err := time.Parse(time.RFC3339, part); err == nil {
			return t.UTC().Unix(), true
		}
		if n, err := strconv.ParseInt(part, 10, 64); err == nil {
			return n, true
		}
	}
	return 0, false
}

// itemID pulls the number out of an item?id= link.
func itemID(n *html.Node) string {
	href := attrOf(n, "href")
	if href == "" {
		if a := findNode(n, func(c *html.Node) bool { return c.Type == html.ElementNode && c.Data == "a" }); a != nil {
			href = attrOf(a, "href")
		}
	}
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	return u.Query().Get("id")
}

func attrOf(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func classOf(n *html.Node, class string) bool {
	for _, c := range strings.Fields(attrOf(n, "class")) {
		if c == class {
			return true
		}
	}
	return false
}

func nodeText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(c *html.Node) {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
		for x := c.FirstChild; x != nil; x = x.NextSibling {
			walk(x)
		}
	}
	walk(n)
	return b.String()
}

func findNode(root *html.Node, match func(*html.Node) bool) *html.Node {
	if match(root) {
		return root
	}
	for c := root.FirstChild; c != nil; c = c.NextSibling {
		if n := findNode(c, match); n != nil {
			return n
		}
	}
	return nil
}

func findNodes(root *html.Node, match func(*html.Node) bool) []*html.Node {
	var out []*html.Node
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if match(n) {
			out = append(out, n)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return out
}

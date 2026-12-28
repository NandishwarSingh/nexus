package fetch

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

const hnWords = "alpha "

func hnText(extra string) string {
	return strings.Repeat(hnWords, 60) + extra
}

// hnRow is one bestcomments row. Empty parts leave that part out of the page.
func hnRow(id, user, age, storyID, story, text string) string {
	userHTML := ""
	if user != "" {
		userHTML = `<a href="user?id=` + user + `" class="hnuser">` + user + `</a> `
	}
	storyHTML := ""
	if storyID != "" || story != "" {
		short := story
		if len(short) > 12 {
			short = short[:12] + "..."
		}
		storyHTML = ` | <span class="onstory"><a href="item?id=` + storyID + `" title="` + story + `">` + short + `</a></span>`
	}
	return `<tr class="athing" id="` + id + `"><td class="ind"></td><td valign="top" class="votelinks">...</td><td class="default"><div style="margin-top:2px; margin-bottom:-10px;"><span class="comhead">` +
		userHTML + `<span class="age" title="` + age + `"><a href="item?id=` + id + `">15 hours ago</a></span> <span id="unv_` + id + `"></span><span class="navs"> | <a href="item?id=` + storyID + `">parent</a> | <a href="item?id=` + storyID + `#` + id + `" rel="nofollow">context</a>` + storyHTML + `</span></span></div><br><div class="comment"><div class="commtext c00">` + text + `</div></div></td></tr>`
}

func hnPage(rows ...string) string {
	return `<!doctype html><html><body><table><tbody>` + strings.Join(rows, "\n") + `</tbody></table></body></html>`
}

// serveHN points the reader at a local page for one test and puts everything back.
func serveHN(t *testing.T, page string, code int) {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if code != 0 && code != http.StatusOK {
			w.WriteHeader(code)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, page)
	}))
	c, u, g := safehttp.Client, hnBestComments, gap
	safehttp.Client, hnBestComments, gap = s.Client(), s.URL, 0
	t.Cleanup(func() {
		s.Close()
		safehttp.Client, hnBestComments, gap = c, u, g
	})
}

func TestHNCommentsFields(t *testing.T) {
	text := `First paragraph, with don&#x27;t and <i>words</i>. ` + strings.Repeat(hnWords, 50) +
		`<p>Second one with a <a href="https:&#x2F;&#x2F;example.org&#x2F;page" rel="nofollow">https:&#x2F;&#x2F;example.org&#x2F;pa...</a>` +
		`<p>&gt; a quoted line<pre><code>  some code` + "\n" + `</code></pre>`
	serveHN(t, hnPage(hnRow("51081269", "tekacs", "2026-12-28T03:22:54", "51080837", "The whole story title", text)), 0)
	items, err := readHNComments(context.Background(), &Fetcher{}, &store.Source{URL: "hackernews:comments"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("got %d items", len(items))
	}
	i := items[0]
	wantBody := "First paragraph, with don't and words. " + strings.TrimSpace(strings.Repeat(hnWords, 50)) +
		"\n\nSecond one with a https://example.org/page\n\n> a quoted line\n\nsome code"
	wantDate := time.Date(2026, 12, 28, 3, 22, 54, 0, time.UTC).Unix()
	if i.Kind != "post" || i.Net != "Hacker News" || i.Site != "Hacker News" || i.By != "Hacker News" {
		t.Errorf("place: %+v", i)
	}
	if i.At != "tekacs" || i.Title != "tekacs on The whole story title" || i.URL != "https://news.ycombinator.com/item?id=51081269" {
		t.Errorf("name and link: %+v", i)
	}
	if i.Date != wantDate {
		t.Errorf("date %d, want %d", i.Date, wantDate)
	}
	if i.Lede != Cut(wantBody, 300) {
		t.Errorf("lede %q, want %q", i.Lede, Cut(wantBody, 300))
	}
	if i.Body != wantBody {
		t.Errorf("body %q, want %q", i.Body, wantBody)
	}
}

func TestHNCommentsRows(t *testing.T) {
	long := strings.Repeat("alpha ", 1201)
	for _, c := range []struct {
		name   string
		rows   []string
		want   int
		wantID string
	}{
		{"a user without a class", []string{hnRow("1", "ann", "2026-12-28T03:22:54", "10", "A story", hnText(""))}, 1, "1"},
		{"a missing user", []string{hnRow("2", "", "2026-12-28T03:22:54", "10", "A story", hnText(""))}, 0, ""},
		{"a missing story", []string{hnRow("3", "ann", "2026-12-28T03:22:54", "", "", hnText(""))}, 0, ""},
		{"too short", []string{hnRow("4", "ann", "2026-12-28T03:22:54", "10", "A story", "Too short.")}, 0, ""},
		{"too long", []string{hnRow("5", "ann", "2026-12-28T03:22:54", "10", "A story", long)}, 0, ""},
		{"mostly a quote", []string{hnRow("6", "ann", "2026-12-28T03:22:54", "10", "A story", `&gt; first<p>&gt; second<p>a normal line `+strings.Repeat(hnWords, 50))}, 0, ""},
		{"one quote among the lines", []string{hnRow("7", "ann", "2026-12-28T03:22:54", "10", "A story", `&gt; a quote<p>one normal line<p>another normal line `+strings.Repeat(hnWords, 50))}, 1, "7"},
		{"the same story twice", []string{
			hnRow("8", "ann", "2026-12-28T03:22:54", "20", "A story", hnText("")),
			hnRow("9", "bob", "2026-12-28T03:22:54", "20", "A story", hnText("")),
		}, 1, "8"},
		{"politics in the story", []string{hnRow("10", "ann", "2026-12-28T03:22:54", "30", "The Trump years", hnText(""))}, 0, ""},
		{"a word that only starts like politics", []string{hnRow("11", "ann", "2026-12-28T03:22:54", "31", "Trumpet lessons", hnText(""))}, 1, "11"},
		{"up to ten", []string{
			hnRow("21", "ann", "2026-12-28T03:22:54", "41", "Story one", hnText("")),
			hnRow("22", "ann", "2026-12-28T03:22:54", "42", "Story two", hnText("")),
			hnRow("23", "ann", "2026-12-28T03:22:54", "43", "Story three", hnText("")),
			hnRow("24", "ann", "2026-12-28T03:22:54", "44", "Story four", hnText("")),
			hnRow("25", "ann", "2026-12-28T03:22:54", "45", "Story five", hnText("")),
			hnRow("26", "ann", "2026-12-28T03:22:54", "46", "Story six", hnText("")),
			hnRow("27", "ann", "2026-12-28T03:22:54", "47", "Story seven", hnText("")),
			hnRow("28", "ann", "2026-12-28T03:22:54", "48", "Story eight", hnText("")),
			hnRow("29", "ann", "2026-12-28T03:22:54", "49", "Story nine", hnText("")),
			hnRow("30", "ann", "2026-12-28T03:22:54", "50", "Story ten", hnText("")),
			hnRow("31", "ann", "2026-12-28T03:22:54", "51", "Story eleven", hnText("")),
			hnRow("32", "ann", "2026-12-28T03:22:54", "52", "Story twelve", hnText("")),
		}, 10, "30"},
		{"a bare row", []string{hnRow("33", "ann", "2026-12-28T03:22:54", "53", "A story", hnText(""))}, 1, "33"},
	} {
		t.Run(c.name, func(t *testing.T) {
			page := hnPage(c.rows...)
			if c.name == "a bare row" {
				page = c.rows[0]
			}
			serveHN(t, page, 0)
			items, err := readHNComments(context.Background(), &Fetcher{}, &store.Source{URL: "hackernews:comments"})
			if err != nil {
				t.Fatal(err)
			}
			if len(items) != c.want {
				t.Fatalf("got %d items, want %d", len(items), c.want)
			}
			if c.want > 0 && items[c.want-1].URL != "https://news.ycombinator.com/item?id="+c.wantID {
				t.Errorf("last URL %q, want id %s", items[c.want-1].URL, c.wantID)
			}
		})
	}
}

func TestHNCommentsDates(t *testing.T) {
	for _, c := range []struct {
		name, age string
		want      int64
	}{
		{"a plain timestamp", "2026-12-28T03:22:54", time.Date(2026, 12, 28, 3, 22, 54, 0, time.UTC).Unix()},
		{"a timestamp with seconds since 1970", "2026-12-28T03:22:54 1766892174", time.Date(2026, 12, 28, 3, 22, 54, 0, time.UTC).Unix()},
		{"only seconds since 1970", "1766892174", 1766892174},
	} {
		t.Run(c.name, func(t *testing.T) {
			serveHN(t, hnPage(hnRow("40", "ann", c.age, "60", "A story", hnText(""))), 0)
			items, err := readHNComments(context.Background(), &Fetcher{}, &store.Source{URL: "hackernews:comments"})
			if err != nil || len(items) != 1 || items[0].Date != c.want {
				t.Fatalf("got %+v, err %v", items, err)
			}
		})
	}
}

func TestHNCommentsBadPages(t *testing.T) {
	t.Run("an empty page", func(t *testing.T) {
		serveHN(t, `<html><body>nothing here</body></html>`, 0)
		_, err := readHNComments(context.Background(), &Fetcher{}, &store.Source{URL: "hackernews:comments"})
		if err == nil || err.Error() != "nothing came from Hacker News" {
			t.Fatalf("it said %v", err)
		}
	})
	t.Run("a 503", func(t *testing.T) {
		serveHN(t, "", http.StatusServiceUnavailable)
		_, err := readHNComments(context.Background(), &Fetcher{}, &store.Source{URL: "hackernews:comments"})
		var code safehttp.StatusError
		if !errors.As(err, &code) || int(code) != http.StatusServiceUnavailable {
			t.Fatalf("it said %v", err)
		}
	})
	t.Run("the context is used", func(t *testing.T) {
		serveHN(t, hnPage(hnRow("50", "ann", "2026-12-28T03:22:54", "70", "A story", hnText(""))), 0)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := readHNComments(ctx, &Fetcher{}, &store.Source{URL: "hackernews:comments"})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("it said %v", err)
		}
	})
}

func TestHNCommentsReaderIsRegistered(t *testing.T) {
	if readers["hncomments"] == nil {
		t.Fatal("the hncomments reader is not registered")
	}
	if !strings.HasPrefix(hnBestComments, "https://news.ycombinator.com/bestcomments") {
		t.Errorf("address is %q", hnBestComments)
	}
}

// Package fetch brings in new things from every source, on a schedule and politely.
package fetch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

type Fetcher struct {
	DB     *store.DB
	Log    *slog.Logger
	Online func(ctx context.Context) bool
	// Apify is the file with the key for Apify, for sites that turn programs away. Empty, there is none.
	Apify string

	mu    sync.Mutex
	hosts map[string]time.Time
}

// dated is how NASA names its picture of the day. The date is shown beside it anyway.
var dated = regexp.MustCompile(`^APOD: \d{4} \w+ \d+ [–-] `)

// reader turns one source's answer into items.
type reader func(ctx context.Context, f *Fetcher, s *store.Source) ([]store.Item, error)

var readers = map[string]reader{
	"feed": readFeed, "youtube": readFeed, "podcast": readFeed, "releases": readFeed,
	"bluesky": readBluesky, "mastodon": readMastodon, "lemmy": readLemmy, "hackernews": readHackerNews, "telegram": readTelegram,
	"commons": readCommons, "apod": readApod, "xkcd": readXkcd, "arxiv": readFeed, "reddit": readReddit, "radio": readRadio, "github": readGitHub, "hncomments": readHNComments, "papers": readPapers,
}

// Run checks once a minute which sources are due, until ctx ends.
func (f *Fetcher) Run(ctx context.Context) {
	for {
		f.round(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Minute):
		}
	}
}

func (f *Fetcher) round(ctx context.Context) {
	due, err := f.DB.Sources(ctx, `WHERE off = 0 AND next_at <= ? ORDER BY next_at LIMIT 60`, time.Now().Unix())
	if err != nil || len(due) == 0 {
		return
	}
	// With the internet off nothing counts as a failure: the sources just wait.
	if f.Online != nil && !f.Online(ctx) {
		return
	}
	jobs := make(chan store.Source)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for s := range jobs {
				f.one(ctx, s)
			}
		})
	}
	for _, s := range due {
		select {
		case jobs <- s:
		case <-ctx.Done():
		}
	}
	close(jobs)
	wg.Wait()
}

// Check reads one source now, whatever its schedule says.
func (f *Fetcher) Check(ctx context.Context, id int64) error {
	l, err := f.DB.Sources(ctx, `WHERE id = ?`, id)
	if err != nil || len(l) == 0 {
		return err
	}
	f.one(ctx, l[0])
	return nil
}

// gap is the time between two requests to the same site.
var gap = 2 * time.Second

// polite waits until the same site may be asked again.
func (f *Fetcher) polite(ctx context.Context, raw string) {
	u, err := url.Parse(raw)
	if err != nil {
		return
	}
	f.mu.Lock()
	if f.hosts == nil {
		f.hosts = map[string]time.Time{}
	}
	at := f.hosts[u.Host]
	if now := time.Now(); at.Before(now) {
		at = now
	}
	f.hosts[u.Host] = at.Add(gap)
	f.mu.Unlock()
	select {
	case <-time.After(time.Until(at)):
	case <-ctx.Done():
	}
}

func (f *Fetcher) one(ctx context.Context, s store.Source) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	read, ok := readers[s.Kind]
	if !ok {
		f.fail(ctx, s, fmt.Errorf("no reader for %q", s.Kind))
		return
	}
	items, err := read(ctx, f, &s)
	if err != nil {
		f.fail(ctx, s, err)
		return
	}
	fresh := 0
	for _, i := range items {
		i.Source.Int64, i.Source.Valid = s.ID, true
		if i.Topic == "" {
			i.Topic = s.Topic
		}
		if i.Title == "" || i.URL == "" {
			continue
		}
		i.Title = dated.ReplaceAllString(i.Title, "")
		if i.Why == "" && s.Because != "" {
			i.Why = "You like " + s.Because + ", and " + s.Title + " is close to that."
		}
		isNew, err := f.DB.Put(ctx, i)
		if err != nil {
			f.Log.Warn("couldn't store an item", "source", s.Title, "err", err)
			continue
		}
		if isNew {
			fresh++
		} else if s.Chosen() {
			if err := f.DB.Adopt(ctx, s, i.URL); err != nil {
				f.Log.Warn("couldn't move an item", "source", s.Title, "err", err)
			}
		}
	}
	if len(items) > 0 {
		if err := f.DB.Judge(ctx, s.ID); err != nil {
			f.Log.Warn("couldn't judge what came in", "source", s.Title, "err", err)
		}
	}
	now := time.Now().Unix()
	if _, err := f.DB.ExecContext(ctx, `UPDATE sources SET last_ok = ?, next_at = ?, fails = 0, error = '', etag = ?, modified = ?, title = CASE WHEN title = '' THEN ? ELSE title END WHERE id = ?`, now, now+s.Every, s.ETag, s.Modified, s.Title, s.ID); err != nil {
		f.Log.Warn("couldn't update a source", "err", err)
	}
	if fresh > 0 {
		f.Log.Info("new items", "source", s.Title, "n", fresh)
	}
}

// fail waits longer after each miss, up to a day, and longer still when a site says no.
func (f *Fetcher) fail(ctx context.Context, s store.Source, cause error) {
	if ctx.Err() != nil && !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return
	}
	wait := min(s.Every<<min(s.Fails, 5), 86400)
	var code safehttp.StatusError
	if errors.As(cause, &code) && (code == http.StatusForbidden || code == http.StatusTooManyRequests || code == http.StatusUnauthorized) {
		wait = max(wait, 6*3600)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, _ = f.DB.ExecContext(ctx, `UPDATE sources SET fails = fails + 1, error = ?, next_at = ? WHERE id = ?`, cause.Error(), time.Now().Unix()+wait, s.ID)
	f.Log.Info("source failed", "source", s.Title, "url", s.URL, "err", cause, "wait", strconv.FormatInt(wait, 10)+"s")
}

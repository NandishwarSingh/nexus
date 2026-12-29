package hub

import (
	"cmp"
	"context"
	"crypto/tls"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/graph"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
	"github.com/NandishwarSingh/nexus/hub/internal/vault"
)

// wellKnown are two addresses that answer day and night, with the names on their certificates.
var wellKnown = map[string]string{"1.1.1.1:443": "one.one.one.one", "9.9.9.9:443": "dns.quad9.net"}

// Online asks two well-known addresses, so an internet that is off for the night isn't taken for broken sources.
// They have to prove who they are: the login page of a Wi-Fi answers for everyone.
func Online(ctx context.Context) bool {
	for a, name := range wellKnown {
		d := tls.Dialer{NetDialer: &net.Dialer{Timeout: 4 * time.Second}, Config: &tls.Config{ServerName: name}}
		ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		c, err := d.DialContext(ctx, "tcp", a)
		cancel()
		if err == nil {
			c.Close()
			return true
		}
	}
	return false
}

// Run does the hub's own work in the background: ties new things to the map every
// few minutes, and once a night looks around, tidies up and makes a copy.
func (h *Hub) Run(ctx context.Context) {
	t := time.NewTicker(3 * time.Minute)
	defer t.Stop()
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-h.saved.heard():
				if _, err := h.FetchBookmarks(ctx, 3); err != nil {
					h.Log.Info("bookmarks", "err", err)
				}
			}
		}
	}()
	for {
		if n, err := h.Graph.Mention(ctx); err != nil {
			h.Log.Warn("map", "err", err)
		} else if n > 0 {
			h.Log.Info("map: tied new things", "n", n)
		}
		h.ReadNew(ctx)
		if n, err := h.FetchBookmarks(ctx, 12); err != nil && !errors.Is(err, vault.ErrLocked) {
			h.Log.Warn("bookmarks", "err", err)
		} else if n > 0 {
			h.Log.Info("bookmarks: read pages", "n", n)
		}
		now := time.Now()
		// The nightly work starts when the internet is back, and catches up later if the machine was off.
		if last := h.DB.Meta(ctx, "night"); last != now.Format(time.DateOnly) && now.Hour()*60+now.Minute() >= 3*60+40 && Online(ctx) {
			h.Night(ctx)
			_ = h.DB.SetMeta(ctx, "night", now.Format(time.DateOnly))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Night is the once-a-day work. Every part runs even when another one fails.
func (h *Hub) Night(ctx context.Context) {
	step := func(name string, f func(context.Context) error) {
		at := time.Now()
		if err := f(ctx); err != nil && ctx.Err() == nil {
			h.Log.Warn("night: "+name, "err", err)
			h.DB.Note(ctx, "problem", "Didn't finish: "+name+". It tries again tomorrow night")
		} else {
			h.Log.Info("night: "+name, "took", time.Since(at).Round(time.Millisecond))
		}
	}
	step("copy of the database", h.copyDB)
	step("growing the map", func(ctx context.Context) error {
		n, err := h.Graph.Grow(ctx, 150, h.Log)
		if n > 0 {
			h.DB.Note(ctx, "map", "Added "+count(n, "link", "links")+" to the map")
			// Old items may name the new things.
			_ = h.DB.SetMeta(ctx, "mentioned", "0")
		}
		return err
	})
	step("what was asked for", h.lookFor)
	step("songs like the ones you like", func(ctx context.Context) error {
		n, err := h.moreSongs(ctx, "", 8)
		if n > 0 {
			h.DB.Note(ctx, "song", "Found "+count(n, "song", "songs")+" that people play together with the ones you like")
		}
		return err
	})
	step("trials", h.trials)
	step("a new topic", h.tryNew)
	step("weak sources", h.weak)
	step("old items", h.prune)
	step("copies", h.tidyCopies)
	step("bins", func(ctx context.Context) error {
		err := h.Lib.EmptyDocs(time.Now())
		if !h.Vault.State().Open {
			err = nil
		}
		return errors.Join(err, h.Lib.Empty(ctx, time.Now()))
	})
	step("removed playlists", func(ctx context.Context) error {
		return h.EmptyPlaylists(ctx, time.Now())
	})
	step("file check", func(ctx context.Context) error {
		bad, err := h.Lib.Check(ctx, 20e9)
		if len(bad) > 0 {
			h.DB.Note(ctx, "problem", count(len(bad), "library file doesn't", "library files don't")+" match their checksum any more")
		}
		return err
	})
}

// copyDB keeps seven nightly copies of the public database.
func (h *Hub) copyDB(ctx context.Context) error {
	if err := os.MkdirAll(h.Backup, 0o700); err != nil {
		return err
	}
	to := filepath.Join(h.Backup, "nexus-"+time.Now().Format("20060102")+".db")
	if _, err := os.Stat(to); err == nil {
		return nil
	}
	if _, err := h.DB.ExecContext(ctx, `VACUUM INTO ?`, to); err != nil {
		return err
	}
	l, err := filepath.Glob(filepath.Join(h.Backup, "nexus-*.db"))
	slices.Sort(l)
	for len(l) > 7 {
		os.Remove(l[0])
		l = l[1:]
	}
	return err
}

/* ------------------------------------------------------------ finding new things -- */

// SourcesFor finds where a thing publishes, from what Wikidata knows about it: its own
// channel, its community, its pictures, and the news that names it.
func (h *Hub) SourcesFor(ctx context.Context, node, label string) (out []store.Source, about string, err error) {
	q, about, claims, err := h.Graph.Facts(ctx, node, label)
	if err != nil {
		return nil, "", err
	}
	if q != "" {
		for _, x := range claims["P2397"] {
			out = append(out, store.Source{Kind: "youtube", URL: "https://www.youtube.com/feeds/videos.xml?channel_id=" + x, Title: label})
		}
		for _, x := range claims["P3984"] {
			out = append(out, store.Source{Kind: "reddit", URL: "https://reddit.com/r/" + x, Title: "r/" + x})
		}
		for _, x := range claims["P373"] {
			out = append(out, store.Source{Kind: "commons", URL: "commons:" + strings.ReplaceAll(x, " ", "_"), Title: label + " on Wikimedia Commons"})
		}
		for _, x := range claims["P12361"] {
			out = append(out, store.Source{Kind: "bluesky", URL: "bluesky:" + x, Title: label + " on Bluesky"})
		}
	}
	out = append(out, store.Source{Kind: "feed", URL: "https://www.bing.com/news/search?format=rss&mkt=en-IN&q=" + url.QueryEscape(`"`+label+`"`), Title: "News about " + label, Must: regexp.QuoteMeta(label)})
	return out, about, nil
}

// start makes a topic on trial with its own sources. It only counts once something came in.
func (h *Hub) start(ctx context.Context, label, node, because string) (string, int, error) {
	src, about, err := h.SourcesFor(ctx, node, label)
	if err != nil {
		return "", 0, err
	}
	id := "t-" + store.ID(strings.ToLower(label))[:8]
	if about == "" {
		about = "Everything about " + label + "."
	} else {
		about = strings.ToUpper(about[:1]) + about[1:] + "."
	}
	now := time.Now()
	if _, err := h.DB.ExecContext(ctx, `INSERT INTO topics (id, name, about, node, slot, because, since, place) VALUES (?, ?, ?, ?, 'new', ?, ?, 90) ON CONFLICT DO NOTHING`, id, label, about, node, because, now.Unix()); err != nil {
		return "", 0, err
	}
	for _, s := range src {
		r, err := h.DB.ExecContext(ctx, `INSERT INTO sources (kind, url, title, topic, every, found_by, trial_until, must, since) VALUES (?, ?, ?, ?, ?, 'nexus', ?, ?, unixepoch()) ON CONFLICT DO NOTHING`, s.Kind, s.URL, s.Title, id, cmp.Or(store.Every[s.Kind], 14400), now.Add(14*24*time.Hour).Unix(), s.Must)
		if err != nil {
			return "", 0, err
		}
		if n, _ := r.LastInsertId(); n > 0 {
			_ = h.Fetch.Check(ctx, n)
		}
	}
	var n int
	_ = h.DB.QueryRowContext(ctx, `SELECT count(*) FROM items WHERE topic = ?`, id).Scan(&n)
	if n < 3 {
		// Too little to be worth a place. The topic goes, its few items with it.
		_, _ = h.DB.ExecContext(ctx, `DELETE FROM items WHERE topic = ?`, id)
		_, _ = h.DB.ExecContext(ctx, `DELETE FROM sources WHERE topic = ?`, id)
		_, err := h.DB.ExecContext(ctx, `DELETE FROM topics WHERE id = ?`, id)
		return "", n, err
	}
	if node != "" {
		_, _ = h.DB.ExecContext(ctx, `UPDATE nodes SET topic = ? WHERE id = ? AND topic = ''`, id, node)
	}
	return id, n, nil
}

const onTrial = 3 // topics of its own at the same time

// tryNew picks something close to what's liked but not followed yet, and gives it a week.
func (h *Hub) tryNew(ctx context.Context) error {
	var now int
	if err := h.DB.QueryRowContext(ctx, `SELECT count(*) FROM topics WHERE slot = 'new' AND id LIKE 't-%'`).Scan(&now); err != nil || now >= onTrial {
		return err
	}
	ts, err := h.topics(ctx)
	if err != nil {
		return err
	}
	taste := h.taste(ctx)
	start := map[string]float64{}
	for _, t := range ts {
		if t.Node != "" && t.Slot == "like" && t.Weight > 0 {
			start[t.Node] = t.Weight * cmp.Or(taste.Topic[t.ID], 1)
		}
	}
	tried := 0
	for _, n := range h.Graph.Spread(start, 120) {
		if n.Topic != "" || h.DB.Meta(ctx, "tried:"+n.ID) != "" || !slices.Contains([]string{"Person", "Film", "Show", "Band", "Genre", "Singer", "Director", "Inventor", "Instrument", "Character", "Software", "Game", "Field", "Actor"}, n.Kind) {
			continue
		}
		if tried++; tried > 6 {
			break
		}
		_ = h.DB.SetMeta(ctx, "tried:"+n.ID, time.Now().Format(time.DateOnly))
		id, count, err := h.start(ctx, n.Label, n.ID, h.through(start, n))
		if err != nil {
			return err
		}
		if id != "" {
			h.DB.Note(ctx, "topic", fmt.Sprintf("Started trying %s, %d so far", n.Label, count))
			return nil
		}
	}
	return nil
}

// through says how a new thing was found.
func (h *Hub) through(start map[string]float64, n graph.Node) string {
	best := []graph.Node(nil)
	for s := range start {
		if p, _ := h.Graph.Path(s, n.ID); p != nil && (best == nil || len(p) < len(best) || len(p) == len(best) && p[0].Label < best[0].Label) {
			best = p
		}
	}
	if len(best) > 1 {
		return "found through " + best[len(best)-2].Label
	}
	return "found on the map"
}

// trials ends the weeks that are over: a kept topic that was opened becomes a liked one, the rest makes room.
func (h *Hub) trials(ctx context.Context) error {
	ts, err := h.DB.Topics(ctx)
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	for _, t := range ts {
		if t.Slot != "new" {
			continue
		}
		var kept string
		var until int64
		var opened, shown, liked int
		err := h.Vault.With(func(db *sql.DB) error {
			_ = db.QueryRow(`SELECT kept, until FROM topic_prefs WHERE topic = ?`, t.ID).Scan(&kept, &until)
			if err := db.QueryRow(`SELECT coalesce(sum(what = 'seen'), 0), coalesce(sum(what IN ('up', 'save')), 0) - coalesce(sum(what = 'down'), 0) FROM marks WHERE topic = ? AND at > ?`, t.ID, now-14*86400).Scan(&opened, &liked); err != nil {
				return err
			}
			return db.QueryRow(`SELECT count(*) FROM shown WHERE slot = 'new' AND at > ?`, now-14*86400).Scan(&shown)
		})
		if err != nil {
			return nil // locked: nothing is decided without knowing what the owner did
		}
		switch {
		case kept == "keep" && until < now && opened+2*liked >= 3:
			_, err = h.DB.ExecContext(ctx, `UPDATE topics SET slot = 'like', because = name WHERE id = ?`, t.ID)
			h.DB.Note(ctx, "trial", t.Name+" stays")
		case kept == "later" && until < now, kept == "keep" && until < now, kept == "" && t.Since < now-14*86400 && opened+liked < 1 && shown > 6:
			if strings.HasPrefix(t.ID, "t-") {
				_, err = h.DB.ExecContext(ctx, `UPDATE sources SET off = 1 WHERE topic = ?`, t.ID)
				if err == nil {
					_, err = h.DB.ExecContext(ctx, `UPDATE topics SET slot = 'surprise', place = 95 WHERE id = ?`, t.ID)
				}
				h.DB.Note(ctx, "trial", t.Name+" made room for something else")
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// lookFor works through what the owner asked it to find.
func (h *Hub) lookFor(ctx context.Context) error {
	type goal struct {
		id    int64
		about string
	}
	var list []goal
	err := h.Vault.With(func(db *sql.DB) error {
		rows, err := db.QueryContext(ctx, `SELECT id, about FROM goals WHERE kind = 'look' AND stopped = 0 AND ended = '' ORDER BY id LIMIT 5`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var g goal
			if err := rows.Scan(&g.id, &g.about); err != nil {
				return err
			}
			list = append(list, g)
		}
		return rows.Err()
	})
	if err != nil {
		return nil
	}
	for _, g := range list {
		id, n, err := h.start(ctx, g.about, "", "you asked for it")
		if err != nil {
			return err
		}
		end := fmt.Sprintf("Found %d things. It's a topic on trial now.", n)
		if id == "" {
			end = "Found too little to show."
		}
		if err := h.Vault.With(func(db *sql.DB) error {
			_, err := db.ExecContext(ctx, `UPDATE goals SET ended = ?, done = ? WHERE id = ?`, end, min(n, 1), g.id)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

// weak rests sources that never worked, or that nobody opened anything from while on trial.
func (h *Hub) weak(ctx context.Context) error {
	r, err := h.DB.ExecContext(ctx, `UPDATE sources SET off = 1 WHERE off = 0 AND found_by IN ('nexus', 'assistant') AND last_ok = 0 AND fails >= 6`)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n > 0 {
		h.DB.Note(ctx, "topic", "Let go of "+count(int(n), "source", "sources")+" that never answered")
	}
	return nil
}

// prune clears old public items so the disk doesn't fill. Anything liked, saved, opened or written on stays.
func (h *Hub) prune(ctx context.Context) error {
	keep, err := h.dear(ctx, true)
	if err != nil {
		return nil // locked: what the owner kept isn't known, so nothing goes
	}
	rows, err := h.DB.QueryContext(ctx, `SELECT id FROM items WHERE kept = 0 AND ((kind IN ('article', 'post') AND date < ? AND added < ?) OR added < ?)`, time.Now().AddDate(0, 0, -60).Unix(), time.Now().AddDate(0, 0, -30).Unix(), time.Now().AddDate(-1, 0, 0).Unix())
	if err != nil {
		return err
	}
	var gone []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		if !keep[id] {
			gone = append(gone, id)
		}
	}
	rows.Close()
	for _, id := range gone {
		if _, err := h.DB.ExecContext(ctx, `DELETE FROM items WHERE id = ?`, id); err != nil {
			return err
		}
		os.Remove(filepath.Join(h.Pics, id+".jpg"))
	}
	if len(gone) > 0 {
		h.DB.Note(ctx, "tidy", "Cleared "+count(len(gone), "old item", "old items"))
	}
	return nil
}

/* ---------------------------------------------------------------------- goals -- */

type Goal struct {
	ID    string `json:"id"`
	What  string `json:"what"`
	Done  int    `json:"done"`
	Of    int    `json:"of"`
	Limit string `json:"limit"`
	By    string `json:"by"`
	Topic string `json:"topic,omitempty"`
}

// Goals is what the hub is working on: what the owner asked for, and the topics it is trying by itself.
func (h *Hub) Goals(ctx context.Context) ([]Goal, error) {
	out := []Goal{}
	ts, err := h.DB.Topics(ctx)
	if err != nil {
		return out, err
	}
	err = h.Vault.With(func(db *sql.DB) error {
		rows, err := db.QueryContext(ctx, `SELECT id, what, done, want, by, ended FROM goals WHERE stopped = 0 AND (ended = '' OR at > unixepoch() - 3 * 86400) ORDER BY id DESC LIMIT 10`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var g Goal
			var id int64
			var ended string
			if err := rows.Scan(&id, &g.What, &g.Done, &g.Of, &g.By, &ended); err != nil {
				rows.Close()
				return err
			}
			g.ID, g.Limit = fmt.Sprint(id), cmp.Or(ended, "Tonight, after 3:40")
			out = append(out, g)
		}
		rows.Close()
		for _, t := range ts {
			if t.Slot != "new" {
				continue
			}
			var opened int
			var kept string
			var until int64
			_ = db.QueryRow(`SELECT kept, until FROM topic_prefs WHERE topic = ?`, t.ID).Scan(&kept, &until)
			if kept == "later" {
				continue
			}
			if err := db.QueryRow(`SELECT count(DISTINCT item) FROM marks WHERE topic = ? AND what IN ('seen', 'up', 'save')`, t.ID).Scan(&opened); err != nil {
				return err
			}
			limit := "It asks you, or gives up after two weeks"
			if kept == "keep" {
				limit = "Until " + time.Unix(until, 0).Format("2 January")
			}
			out = append(out, Goal{What: "Find out if you like " + t.Name, Done: min(opened, 3), Of: 3, Limit: limit, By: "nexus", Topic: t.ID})
		}
		return nil
	})
	return out, err
}

/* --------------------------------------------------------------------- status -- */

type Status struct {
	Items    int              `json:"items"`
	Sources  int              `json:"sources"`
	Failing  []map[string]any `json:"failing"`
	Nodes    int              `json:"nodes"`
	Links    int              `json:"links"`
	Free     int64            `json:"free"`
	Library  int64            `json:"library"`
	Night    string           `json:"night"`
	Copies   int              `json:"copies"`
	Events   []map[string]any `json:"events"`
	Vault    any              `json:"vault"`
	Claude   bool             `json:"claude"`
	Online   bool             `json:"online"`
	Blocker  *Blocker         `json:"blocker,omitempty"`
	Pictures int              `json:"pictures"`
	Share    string           `json:"share,omitempty"`
	Guests   bool             `json:"guests"`
	Refused  int              `json:"refused"`
}

func (h *Hub) Status(ctx context.Context) Status {
	s := Status{Free: h.Lib.Free(), Night: h.DB.Meta(ctx, "night"), Vault: h.Lock(), Claude: h.Asker != nil && h.Asker.Ready(ctx), Online: Online(ctx), Failing: []map[string]any{}, Events: []map[string]any{}, Blocker: blocker(ctx)}
	s.Nodes, s.Links = h.Graph.Size()
	s.Share, s.Guests = h.Share, h.DB.Meta(ctx, "guests") != "off"
	if _, why, _, _, err := h.DB.TurnedAway(ctx, 0); err == nil {
		for _, n := range why {
			s.Refused += n
		}
	}
	_ = h.DB.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(img_state = 'ok'), 0) FROM items WHERE fit = 1`).Scan(&s.Items, &s.Pictures)
	_ = h.DB.QueryRowContext(ctx, `SELECT count(*) FROM sources WHERE off = 0`).Scan(&s.Sources)
	_ = h.DB.QueryRowContext(ctx, `SELECT coalesce(sum(size), 0) FROM files`).Scan(&s.Library)
	if l, err := filepath.Glob(filepath.Join(h.Backup, "nexus-*.db")); err == nil {
		s.Copies = len(l)
	}
	if l, err := h.DB.Sources(ctx, `WHERE off = 0 AND fails > 0 ORDER BY fails DESC, title LIMIT 60`); err == nil {
		for _, x := range l {
			s.Failing = append(s.Failing, map[string]any{"title": cmp.Or(x.Title, x.URL), "error": x.Error, "fails": x.Fails, "next": time.Unix(x.NextAt, 0).UTC().Format(time.RFC3339)})
		}
	}
	if rows, err := h.DB.QueryContext(ctx, `SELECT at, what, text FROM events ORDER BY at DESC LIMIT 30`); err == nil {
		defer rows.Close()
		for rows.Next() {
			var at int64
			var what, text string
			if rows.Scan(&at, &what, &text) == nil {
				s.Events = append(s.Events, map[string]any{"at": time.Unix(at, 0).UTC().Format(time.RFC3339), "what": what, "text": text})
			}
		}
	}
	return s
}

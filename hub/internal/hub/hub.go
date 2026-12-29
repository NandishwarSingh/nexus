// Package hub joins everything into what the app shows: the feed, topics, search, the map, the library and the vault.
package hub

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/board"
	"github.com/NandishwarSingh/nexus/hub/internal/fetch"
	"github.com/NandishwarSingh/nexus/hub/internal/graph"
	"github.com/NandishwarSingh/nexus/hub/internal/library"
	"github.com/NandishwarSingh/nexus/hub/internal/rank"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
	"github.com/NandishwarSingh/nexus/hub/internal/vault"
)

type Hub struct {
	DB    *store.DB
	Vault *vault.Vault
	Lib   *library.Library
	Graph *graph.Graph
	Fetch *fetch.Fetcher
	// Board is the serial port the key board is on. It may be nil.
	Board *board.Board
	Log   *slog.Logger
	// Pics is where the copies of pictures lie, Backup where the nightly copies go.
	Pics, Backup string
	// Copies is where the hub's own copies of videos and episodes lie, and CopiesMost how many bytes they may take.
	Copies     string
	CopiesMost int64
	// Asker answers in words when the owner has signed in to Claude on this machine. It may be nil.
	// SignIn is the command that signs Claude in on this machine, shown in the app.
	SignIn string
	Asker  Asker
	// Guest is set on the copy of the hub that visitors see, see guest.go.
	Guest bool
	// Study is the folder with the posts of study mode, see study.go. Empty or missing, there is no such mode.
	Study string
	// Share is the public address visitors come by. Empty, there are no visitors.
	Share string

	mu      sync.Mutex
	lines   map[string]*line
	order   []string
	keep    shelf // only for visitors
	tunes   tunes
	hits    hits
	reading sync.Mutex
	saved   bell // a page was just bookmarked
	brain   brain
	// finding keeps two searches for new songs from running at once.
	finding sync.Mutex
}

// line is one visit's feed: what was shown so far, so a second page follows from the first.
type line struct {
	ids  []string
	seed uint64
	// reel is the page that scrolls one thing at a time, with its own things in it.
	reel bool
	// makers are who made what's in it, in the same order.
	makers []string
}

// View is an item the way the app reads it.
type View struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Title   string   `json:"title"`
	By      string   `json:"by"`
	Site    string   `json:"site"`
	Topic   string   `json:"topic"`
	Slot    string   `json:"slot"`
	Fresh   string   `json:"fresh,omitempty"`
	Because string   `json:"because"`
	Why     string   `json:"why"`
	Path    []string `json:"path"`
	Len     string   `json:"len,omitempty"`
	Views   int64    `json:"views,omitempty"`
	Likes   int64    `json:"likes,omitempty"`
	Date    string   `json:"date,omitempty"`
	YT      string   `json:"yt,omitempty"`
	Img     string   `json:"img,omitempty"`
	Src     string   `json:"src,omitempty"`
	Text    string   `json:"text,omitempty"`
	URL     string   `json:"url"`
	Credit  string   `json:"credit,omitempty"`
	Lede    string   `json:"lede,omitempty"`
	News    bool     `json:"news,omitempty"`
	Note    string   `json:"note,omitempty"`
	Net     string   `json:"net,omitempty"`
	Who     string   `json:"who,omitempty"`
	At      string   `json:"at,omitempty"`
	Av      string   `json:"av,omitempty"`
	W       int      `json:"w,omitempty"`
	H       int      `json:"h,omitempty"`
	Talk    int      `json:"talk,omitempty"`
	Lib     *LibRef  `json:"lib,omitempty"`
	// Bundle says that this one stands for several of the same maker.
	Bundle *Bundle `json:"bundle,omitempty"`
	// Aim says which of the owner's goals it helps with.
	Aim *AimRef `json:"aim,omitempty"`
}

type LibRef struct {
	Work string `json:"work"`
	Part string `json:"part"`
}

func clock(s int) string {
	if s <= 0 {
		return ""
	}
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

type names map[string]store.Topic

func (h *Hub) topics(ctx context.Context) (names, error) {
	l, err := h.DB.Topics(ctx)
	m := names{}
	for _, t := range l {
		m[t.ID] = t
	}
	return m, err
}

func (h *Hub) view(i store.Item, ts names, full bool) View {
	t := ts[i.Topic]
	i.Title, i.By = tidy(i)
	v := View{ID: i.ID, Kind: i.Kind, Title: i.Title, By: i.By, Site: i.Site, Topic: i.Topic, Slot: t.Slot, Because: t.Because, Why: i.Why, Path: []string{}, Len: clock(i.Len), Views: i.Views, Likes: i.Likes, YT: i.YT, URL: i.URL,
		Credit: i.Credit, Lede: noEmojis(i.Lede), Net: i.Net, Who: i.Who, At: i.At, W: i.W, H: i.H, Talk: i.Said}
	if i.Kind != "radio" && i.Date > 0 {
		v.Date = time.Unix(i.Date, 0).UTC().Format(time.RFC3339)
	}
	if i.Path != "" {
		v.Path = strings.Split(i.Path, ",")
	}
	if t.Slot == "new" {
		v.Fresh = "topic"
	}
	if t.Slot == "news" {
		v.News, v.Slot = true, "like"
	}
	if i.ImgState == "ok" {
		v.Img = "/img/" + i.ID + ".jpg"
	} else {
		v.W, v.H = 0, 0
	}
	if i.Av != "" {
		v.Av = "/img/av-" + store.ID(i.Av) + ".jpg"
	}
	if v.Src = i.Src; strings.HasPrefix(i.Src, "http://") {
		// The app is served over a safe connection, so an old station is passed on by the hub.
		v.Src = "/radio/" + i.ID
	}
	if i.Copy != "" && !h.Guest {
		v.Src = "/copy/" + i.ID
	}
	if i.Kind == "post" && !full {
		v.Text = fetch.Cut(i.Body, 420)
	}
	if full {
		v.Text = i.Body
	}
	if v.Why == "" {
		v.Why = why(i, t)
	}
	if h.Guest {
		v.Because, v.Why = "", guestWhy(i, t)
	}
	return v
}

func why(i store.Item, t store.Topic) string {
	fresh := t.Name + " is new here"
	if t.Because != "" {
		fresh += ", " + t.Because
	}
	switch {
	case t.Slot == "news":
		return "This is today's news from " + i.Site + ". Everyone would see it, so it says nothing about you."
	case t.Slot == "surprise" && t.Because != "":
		return "You like " + t.Because + ", and " + strings.ToLower(t.Name[:1]) + t.Name[1:] + " is one step away from that. It came from " + i.Site + "."
	case t.Slot == "new":
		return fresh + ". It gets a few places a day until you say whether it stays."
	}
	if t.Slot == "like" && t.Because != "" {
		return t.Because + " is on your list, and this came in from " + i.Site + "."
	}
	return "You follow " + t.Name + ", and this came in from " + i.Site + "."
}

/* ----------------------------------------------------------- what's personal -- */

// Marks is everything the owner said about items and topics.
type Marks struct {
	Votes    map[string]string `json:"votes"`
	Saved    []string          `json:"saved"`
	Seen     []string          `json:"seen"`
	Muted    []string          `json:"muted"`
	Followed []string          `json:"followed"`
	Kept     map[string]string `json:"kept"`
}

func (h *Hub) Marks(ctx context.Context) (Marks, error) {
	m := Marks{Votes: map[string]string{}, Kept: map[string]string{}, Saved: []string{}, Seen: []string{}, Muted: []string{}, Followed: []string{}}
	left := map[string]bool{}
	err := h.Vault.With(func(db *sql.DB) error {
		rows, err := db.QueryContext(ctx, `SELECT item, what FROM marks WHERE what <> 'done' ORDER BY at DESC LIMIT 4000`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var i, w string
			if err := rows.Scan(&i, &w); err != nil {
				rows.Close()
				return err
			}
			switch w {
			case "up", "down":
				m.Votes[i] = w
			case "save":
				m.Saved = append(m.Saved, i)
			case "seen":
				m.Seen = append(m.Seen, i)
			}
		}
		rows.Close()
		rows, err = db.QueryContext(ctx, `SELECT topic, muted, followed, kept FROM topic_prefs`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var t, k string
			var muted, followed bool
			if err := rows.Scan(&t, &muted, &followed, &k); err != nil {
				return err
			}
			if muted {
				m.Muted = append(m.Muted, t)
			}
			if !followed {
				left[t] = true
			}
			if k != "" {
				m.Kept[t] = k
			}
		}
		return rows.Err()
	})
	ts, terr := h.DB.Topics(ctx)
	for _, t := range ts {
		if !left[t.ID] && (t.Slot != "new" || m.Kept[t.ID] == "keep") {
			m.Followed = append(m.Followed, t.ID)
		}
	}
	return m, cmp.Or(err, terr)
}

// taste turns likes, skips and what was opened into weights.
// Every like loses half its say in a month, so old moods fade.
func (h *Hub) taste(ctx context.Context) rank.Taste {
	t := rank.Taste{Topic: map[string]float64{}, Source: map[string]float64{}, Kind: map[string]float64{}}
	topic, source, kind := map[string]float64{}, map[string]float64{}, map[string]float64{}
	now := time.Now().Unix()
	_ = h.Vault.With(func(db *sql.DB) error {
		rows, err := db.QueryContext(ctx, `SELECT item, what, at FROM marks WHERE at > ?`, now-120*86400)
		if err != nil {
			return err
		}
		type mark struct {
			w float64
		}
		marks := map[string]mark{}
		for rows.Next() {
			var item, what string
			var at int64
			if rows.Scan(&item, &what, &at) != nil {
				continue
			}
			w := map[string]float64{"up": 1, "save": 0.8, "done": 0.6, "seen": 0.12, "down": -1.2}[what]
			m := marks[item]
			m.w += w * math.Pow(0.5, float64(now-at)/(30*86400))
			marks[item] = m
		}
		rows.Close()
		for id, m := range marks {
			var tp, by, k string
			// Songs are judged one by one, see songs.go.
			if h.DB.QueryRowContext(ctx, `SELECT topic, by, kind FROM items WHERE id = ?`, id).Scan(&tp, &by, &k) == nil && k != "song" {
				topic[tp] += m.w * 0.18
				source[by] += m.w * 0.3
				kind[k] += m.w * 0.06
			}
		}
		// "More of this" and "less of this" are kept as plain numbers beside it.
		rows, err = db.QueryContext(ctx, `SELECT k, v FROM prefs WHERE k LIKE 'weight:%'`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var k string
			var v float64
			if rows.Scan(&k, &v) == nil {
				topic[strings.TrimPrefix(k, "weight:")] += v
			}
		}
		return nil
	})
	fill := func(to, from map[string]float64) {
		for k, v := range from {
			to[k] = math.Min(3, math.Max(0.15, math.Exp(v)))
		}
	}
	fill(t.Topic, topic)
	fill(t.Source, source)
	fill(t.Kind, kind)
	t.Item = h.songTaste(ctx, time.Now()).factors()
	h.marksNow(ctx).into(&t)
	return t
}

/* ------------------------------------------------------------------ the feed -- */

// ready picks items that have their picture and text, so nothing in the feed is half there.
// wantedPull is how close to a liked song another one has to be to say so on its card.
const wantedPull = 0.3

const ready = `(img_state = 'ok' OR ((img = '' OR img_state = 'none') AND kind IN ('article', 'post'))) AND (kind <> 'article' OR read_state <> '')`

// pool is everything that could come next for one visit.
func (h *Hub) pool(ctx context.Context, l *line) ([]rank.Thing, map[string]View, error) {
	if !h.Guest {
		return h.choose(ctx, l)
	}
	// All visitors choose from the same things, so those are looked up once a minute and not for each of them.
	type both struct {
		pool  []rank.Thing
		views map[string]View
	}
	what := "pool"
	if l.reel {
		what = "reel"
	}
	b, err := kept(h, what, func() (both, error) {
		p, v, err := h.choose(ctx, &line{reel: l.reel})
		return both{p, v}, err
	})
	if err != nil {
		return nil, nil, err
	}
	had := map[string]bool{}
	for _, id := range l.ids {
		had[id] = true
	}
	out := make([]rank.Thing, 0, len(b.pool))
	for _, t := range b.pool {
		if !had[t.ID] {
			out = append(out, t)
		}
	}
	return out, b.views, nil
}

// past is what the owner saw, voted on or turned off, and so doesn't get again.
func (h *Hub) past(ctx context.Context, line *line, now time.Time) (m Marks, skip, off map[string]bool) {
	m, _ = h.Marks(ctx)
	skip = map[string]bool{}
	for id := range m.Votes {
		skip[id] = true
	}
	for _, id := range m.Seen {
		skip[id] = true
	}
	for _, id := range line.ids {
		skip[id] = true
	}
	_ = h.Vault.With(func(db *sql.DB) error {
		rows, err := db.QueryContext(ctx, `SELECT item FROM shown WHERE at > ?`, now.Add(-10*24*time.Hour).Unix())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				skip[id] = true
			}
		}
		return nil
	})
	off = map[string]bool{}
	for _, t := range m.Muted {
		off[t] = true
	}
	for t, k := range m.Kept {
		off[t] = off[t] || k == "later"
	}
	return m, skip, off
}

func (h *Hub) choose(ctx context.Context, line *line) ([]rank.Thing, map[string]View, error) {
	if line.reel {
		return h.chooseReel(ctx, line)
	}
	ts, err := h.topics(ctx)
	if err != nil {
		return nil, nil, err
	}
	now := time.Now()
	m, skip, off := h.past(ctx, line, now)
	songs, marks := h.songTaste(ctx, now), h.marksNow(ctx)
	due := func(id string) bool { return songs.due[id] && !slices.Contains(line.ids, id) }
	items, err := h.DB.Items(ctx, `WHERE (date > ? OR kept = 1 OR source IS NULL OR kind NOT IN ('article', 'post')) AND kind NOT IN ('radio', 'short') AND `+ready+` ORDER BY date DESC LIMIT 5000`, now.Add(-45*24*time.Hour).Unix())
	if err != nil {
		return nil, nil, err
	}
	views := map[string]View{}
	var pool []rank.Thing
	told := map[string][]string{}
	best, most := map[string]string{}, map[string]int64{}
	// Three skips and not one like, and that channel or paper is done here.
	skipped := map[string]int{}
	for _, i := range items {
		switch {
		case i.Kind == "song":
		case m.Votes[i.ID] == "down":
			skipped[i.By]++
		case m.Votes[i.ID] == "up" || slices.Contains(m.Saved, i.ID):
			skipped[i.By] = -1000
		}
	}
	for _, i := range items {
		if k := sameSong(i); k != "" && (skip[i.ID] || best[k] == "" || !skip[best[k]] && most[k] < i.Views) {
			// The video, the words and the live take of a song are one song: the one most people played.
			best[k], most[k] = i.ID, i.Views
		}
		if skip[i.ID] && (i.Kind == "article" || i.Kind == "post") {
			told[i.Topic] = append(told[i.Topic], i.Title)
		}
	}
	lead, bundles := bundled(items, skip)
	fresh := h.freshSources(ctx, now)
	for _, i := range items {
		t := ts[i.Topic]
		if i.Kind == "song" && due(i.ID) && !off[i.Topic] {
			pool = append(pool, rank.Thing{ID: i.ID, Topic: i.Topic, Source: i.By, Kind: i.Kind, Slot: rank.Like, Date: now, Views: i.Views, Likes: i.Likes, Weight: t.Weight, Again: true})
			v := h.view(i, ts, false)
			v.Slot, v.Fresh, v.Note = rank.Like, "", "You like this one"
			views[i.ID] = v
			continue
		}
		wanted := i.Kind == "song" && songs.pull[i.ID] >= wantedPull
		if x, ok := lead[i.ID]; ok && x != i.ID && !(wanted && x == "-") {
			// Another one stands for it. When the album already came by, only the songs that are wanted follow.
			continue
		}
		if skip[i.ID] || off[i.Topic] || skipped[i.By] >= 3 || t.Slot == "news" || t.Slot == "" || t.Weight <= 0 {
			continue
		}
		if k := sameSong(i); k != "" && best[k] != i.ID {
			continue
		}
		// Ten papers write about the same evening. One of them is enough.
		if i.Kind == "article" || i.Kind == "post" {
			if slices.ContainsFunc(told[i.Topic], func(x string) bool { return store.SameStory(x, i.Title) }) {
				continue
			}
			told[i.Topic] = append(told[i.Topic], i.Title)
		}
		thing := rank.Thing{ID: i.ID, Topic: i.Topic, Source: i.By, Kind: i.Kind, Slot: t.Slot, Date: counts(i, now), Views: i.Views, Likes: i.Likes, Weight: t.Weight}
		v := h.view(i, ts, false)
		if i.Kind != "song" {
			thing.Place = cmp.Or(i.Net, i.Site)
		}
		v.Bundle = bundles[i.ID]
		if v.Fresh == "" && fresh[i.Source.Int64] {
			v.Fresh = "maker"
		}
		if wanted {
			if x, err := h.DB.Item(ctx, songs.like[i.ID]); err == nil {
				title, _ := tidy(x)
				v.Note = "Close to " + title
			}
		}
		marks.onto(&v, &thing)
		pool = append(pool, thing)
		views[i.ID] = v
	}
	for _, v := range h.ownForFeed(ctx, m.Seen) {
		if skip[v.ID] || songs.due[v.ID] {
			continue
		}
		pool = append(pool, rank.Thing{ID: v.ID, Topic: v.Topic, Source: "library", Kind: v.Kind, Slot: rank.Like, Date: now.Add(-24 * time.Hour), Own: true})
		views[v.ID] = v
	}
	return pool, views, nil
}

// Page gives part of a feed. An unknown or empty name starts a new one.
func (h *Hub) Page(ctx context.Context, name string, at, n int) (string, []View, error) {
	return h.page(ctx, name, false, at, n)
}

func (h *Hub) page(ctx context.Context, name string, reel bool, at, n int) (string, []View, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.lines == nil {
		h.lines = map[string]*line{}
	}
	l := h.lines[name]
	if l == nil || l.reel != reel {
		b := make([]byte, 8)
		rand.Read(b)
		name, at = hex.EncodeToString(b), 0
		l = &line{seed: binary.BigEndian.Uint64(b), reel: reel}
		h.lines[name] = l
		h.order = append(h.order, name)
		most := 40
		if h.Guest {
			most = 300
		}
		if len(h.order) > most {
			delete(h.lines, h.order[0])
			h.order = h.order[1:]
		}
	}
	at = min(max(at, 0), len(l.ids))
	if at+n > len(l.ids) {
		pool, views, err := h.pool(ctx, l)
		if err != nil {
			return "", nil, err
		}
		// Whole tens, so every ten keeps its four, four and two.
		want := (at + n - len(l.ids) + 9) / 10 * 10
		taste := h.taste(ctx)
		taste.Late = l.makers
		next := rank.Mix(pool, taste, want, time.Now(), l.seed+uint64(len(l.ids)))
		out, err := h.Views(ctx, l.ids[at:])
		if err != nil {
			return "", nil, err
		}
		for _, t := range next {
			l.ids, l.makers = append(l.ids, t.ID), append(l.makers, t.Source)
			out = append(out, views[t.ID])
		}
		return name, out, nil
	}
	out, err := h.Views(ctx, l.ids[at:at+n])
	return name, out, err
}

// Peek gives what a new visit would start with, without counting as one.
func (h *Hub) Peek(ctx context.Context, n int) ([]View, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	pool, views, err := h.pool(ctx, &line{})
	if err != nil {
		return nil, err
	}
	now := time.Now()
	out := []View{}
	for _, t := range rank.Mix(pool, h.taste(ctx), n, now, uint64(now.UnixNano())) {
		out = append(out, views[t.ID])
	}
	return out, nil
}

// Views finds items by name, in the order asked, and leaves out the ones that are gone.
func (h *Hub) Views(ctx context.Context, ids []string) ([]View, error) {
	ts, err := h.topics(ctx)
	if err != nil {
		return nil, err
	}
	out := []View{}
	var own map[string]View
	for _, id := range ids {
		if strings.HasPrefix(id, "lib-") {
			if own == nil {
				own = h.ownViews(ctx)
			}
			if v, ok := own[id]; ok {
				out = append(out, v)
			}
			continue
		}
		if i, err := h.DB.Item(ctx, id); err == nil {
			out = append(out, h.view(i, ts, false))
		}
	}
	return out, nil
}

func (h *Hub) list(ctx context.Context, where string, args ...any) ([]View, error) {
	ts, err := h.topics(ctx)
	if err != nil {
		return nil, err
	}
	items, err := h.DB.Items(ctx, where, args...)
	out := []View{}
	for _, i := range items {
		out = append(out, h.view(i, ts, false))
	}
	return out, err
}

// Headlines takes the newest story of each paper in turn, so no one paper fills the box.
func (h *Hub) Headlines(ctx context.Context, n int) ([]View, error) {
	l, err := h.list(ctx, `WHERE topic IN (SELECT id FROM topics WHERE slot = 'news') AND date > ? AND img_state = 'ok' ORDER BY date DESC LIMIT 200`, time.Now().Add(-36*time.Hour).Unix())
	if err != nil {
		return nil, err
	}
	return turns(l, n, func(v View) string { return v.Site }), nil
}

func turns(l []View, n int, by func(View) string) []View {
	groups := map[string][]View{}
	var order []string
	for _, v := range l {
		k := by(v)
		if groups[k] == nil {
			order = append(order, k)
		}
		groups[k] = append(groups[k], v)
	}
	out := []View{}
	for r := 0; len(out) < n; r++ {
		some := false
		for _, k := range order {
			if r < len(groups[k]) && len(out) < n {
				out, some = append(out, groups[k][r]), true
			}
		}
		if !some {
			break
		}
	}
	return out
}

// Songs is the day's mix: what's liked first, never two of the same singer in a row.
func (h *Hub) Songs(ctx context.Context, n int) ([]View, error) {
	l, err := h.list(ctx, `WHERE kind = 'song' AND img_state = 'ok' ORDER BY kept DESC, date DESC LIMIT 800`)
	if err != nil {
		return nil, err
	}
	for _, v := range h.ownForFeed(ctx, nil) {
		if v.Kind == "song" {
			l = append(l, v)
		}
	}
	m, _ := h.Marks(ctx)
	taste := h.taste(ctx)
	y, d := time.Now().Year(), time.Now().YearDay()
	r := newRand(uint64(y*1000 + d))
	now := time.Now()
	type scored struct {
		v View
		s float64
	}
	var s []scored
	for _, v := range l {
		if m.Votes[v.ID] == "down" || slices.Contains(m.Muted, v.Topic) {
			continue
		}
		x := rank.Score(rank.Thing{ID: v.ID, Topic: v.Topic, Source: v.By, Kind: "song", Date: now, Views: v.Views, Likes: v.Likes, Own: v.Lib != nil}, taste, now, r)
		s = append(s, scored{v, x})
	}
	slices.SortFunc(s, func(a, b scored) int { return cmp.Compare(b.s, a.s) })
	out := []View{}
	by, topic := map[string]int{}, map[string]int{}
	for len(out) < n && len(s) > 0 {
		best, at := -1.0, 0
		for k, x := range s[:min(len(s), 150)] {
			v := x.s * math.Pow(0.4, float64(by[x.v.By])) * math.Pow(0.75, float64(topic[x.v.Topic]))
			if len(out) > 0 && out[len(out)-1].By == x.v.By {
				v *= 0.05
			}
			if v > best {
				best, at = v, k
			}
		}
		out = append(out, s[at].v)
		by[s[at].v.By]++
		topic[s[at].v.Topic]++
		s = slices.Delete(s, at, at+1)
	}
	return out, nil
}

/* --------------------------------------------------------------- own things -- */

func (h *Hub) ownView(w library.WorkView, p library.PartView, k int, topics map[string]string) View {
	kind := map[string]string{"film": "film", "series": "episode", "album": "song"}[w.Kind]
	v := View{ID: "lib-" + p.ID, Kind: kind, Topic: cmp.Or(w.Topic, topics[strings.ToLower(w.Title)], "library"), Site: "your library", Slot: "like", Path: []string{}, Len: clock(int(p.Len)), Src: "/media/" + p.ID, Lib: &LibRef{w.ID, p.ID}, W: 16, H: 9,
		Date: time.Unix(w.Added, 0).UTC().Format(time.RFC3339), Why: "This is your own copy. It stays until you remove it."}
	img := p.Img
	switch kind {
	case "song":
		v.Title, v.By, v.W, v.H, v.Note = p.Title, cmp.Or(p.By, w.By, w.Title), 1, 1, "From your own songs"
		img = cmp.Or(p.Img, w.Cover)
	case "episode":
		v.Title, v.By, v.Note = w.Title+": "+p.Title, fmt.Sprintf("S%d E%d", p.Season, p.Episode), "Next in a series you have"
	default:
		v.Title, v.By, v.Note = w.Title, "Film", "In your library, not opened yet"
		if w.Year > 0 {
			v.By = fmt.Sprint(w.Year)
		}
		if len(w.Parts) > 1 {
			v.Title = fmt.Sprintf("%s, part %d", w.Title, k+1)
		}
	}
	if img != "" {
		v.Img = "/art/" + img
	}
	return v
}

func (h *Hub) byLabel(ctx context.Context) map[string]string {
	m := map[string]string{}
	rows, err := h.DB.QueryContext(ctx, `SELECT lower(label), topic FROM nodes WHERE topic NOT IN ('', '-')`)
	if err != nil {
		return m
	}
	defer rows.Close()
	for rows.Next() {
		var l, t string
		if rows.Scan(&l, &t) == nil {
			m[l] = t
		}
	}
	return m
}

func (h *Hub) ownViews(ctx context.Context) map[string]View {
	out := map[string]View{}
	if h.Guest {
		return out
	}
	works, err := h.Lib.Works(ctx, false)
	if err != nil {
		return out
	}
	topics := h.byLabel(ctx)
	for _, w := range works {
		for k, p := range w.Parts {
			out["lib-"+p.ID] = h.ownView(w, p, k, topics)
		}
	}
	return out
}

// ownForFeed offers a film, the next episode of a series and two songs of an album, newest first.
func (h *Hub) ownForFeed(ctx context.Context, seen []string) []View {
	if h.Guest {
		return nil
	}
	works, err := h.Lib.Works(ctx, false)
	if err != nil || len(works) == 0 {
		return nil
	}
	topics := h.byLabel(ctx)
	old := map[string]bool{}
	for _, id := range seen {
		old[id] = true
	}
	var out []View
	for _, w := range works {
		if w.Quiet {
			continue
		}
		most := 1
		if w.Kind == "album" {
			most = 2
		}
		for k, p := range w.Parts {
			if most == 0 {
				break
			}
			if p.State != "ready" || old["lib-"+p.ID] {
				continue
			}
			most--
			out = append(out, h.ownView(w, p, k, topics))
		}
	}
	return out
}

// counts is the day a thing's age is counted from.
func counts(i store.Item, now time.Time) time.Time {
	d := time.Unix(i.Date, 0)
	later := func(o time.Time) {
		if o.After(d) {
			d = o
		}
	}
	switch {
	case i.Kept:
		// Hand-picked things don't grow old, they take their turn.
		return now.AddDate(0, 0, -5)
	case !i.Source.Valid:
		// What was looked for is new on the day it was found, however old it is.
		later(time.Unix(i.Added, 0))
	}
	if i.Kind == "song" {
		later(now.AddDate(0, 0, -60))
	}
	return d
}

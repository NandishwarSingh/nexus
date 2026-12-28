package hub

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/fetch"
	"github.com/NandishwarSingh/nexus/hub/internal/rank"
	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// Songs are liked one by one. A like says nothing about the topic a song is filed under: it brings that
// very song back now and then, lifts the songs that sound like it, and a skip does the opposite.

const (
	backAfter = 20 * time.Hour      // a liked song comes back the next day at the earliest
	backMost  = 10 * 24 * time.Hour // and waits longer each time it's passed over, but never longer than this
	foundADay = 12                  // new songs brought in for the likes, in one day
	foundWhy  = "Often played together with "
)

var (
	split = regexp.MustCompile(`\s*(?:,|&|\band\b|\bx\b|\bft\.?|\bfeat\.?)\s*`)
	label = regexp.MustCompile(`(?i)\b(?:records?|music|series|company|entertainment|films?|official|studios?|worldwide|media|productions?|tv)\b`)
	// Not the song itself but something made out of it.
	made = regexp.MustCompile(`(?i)\b(?:live|jukebox|mashup|remix|re-?mix|lo-?fi|slowed|reverb|karaoke|status|non-?stop|8d|cover|instrumental|dj|teaser|trailer|shorts?|reaction|full album|playlist|making of)\b`)
)

// tunes keeps the reckoning between two pages of a feed.
type tunes struct {
	mu   sync.Mutex
	near *rank.Songs
	all  []string
	at   time.Time
	// sign says which votes the pulls below were worked out from.
	sign string
	pull map[string]float64
	like map[string]string
}

// songTaste is what the likes and skips say about songs.
type songTaste struct {
	pull map[string]float64
	like map[string]string // the liked song each is closest to
	due  map[string]bool   // liked songs that may come back now
	last map[string]int64  // when each was last played
}

// closeness reads which songs are played around which.
func (h *Hub) closeness(ctx context.Context) (*rank.Songs, []string, error) {
	t := &h.tunes
	if t.near != nil && time.Since(t.at) < 10*time.Minute {
		return t.near, t.all, nil
	}
	l, err := h.DB.Items(ctx, `WHERE kind = 'song'`)
	if err != nil {
		return nil, nil, err
	}
	who, by, all := map[string][]string{}, map[string][]string{}, []string{}
	for _, i := range l {
		_, name := tidy(i)
		who[i.ID] = singers(name)
		if i.YT != "" {
			by[i.YT] = append(by[i.YT], i.ID)
		}
		all = append(all, i.ID)
	}
	around := map[string][]string{}
	rows, err := h.DB.QueryContext(ctx, `SELECT yt, place, other, by FROM alike ORDER BY yt, place`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var yt, other, name string
		var place int
		if err := rows.Scan(&yt, &place, &other, &name); err != nil {
			return nil, nil, err
		}
		for _, id := range by[yt] {
			around[id] = append(around[id], other)
			if place == 0 {
				who[id] = append(who[id], singers(name)...)
			}
		}
	}
	t.near, t.all, t.at, t.sign = rank.NewSongs(around, who), all, time.Now(), ""
	return t.near, t.all, rows.Err()
}

// singers splits "Ann & Bob, Cem" and leaves out record companies, which are on everything they sell.
func singers(by string) (out []string) {
	for _, n := range split.Split(by, -1) {
		if n = strings.TrimSpace(n); len([]rune(n)) > 1 && !label.MatchString(n) {
			out = append(out, n)
		}
	}
	return out
}

func (h *Hub) songTaste(ctx context.Context, now time.Time) songTaste {
	out := songTaste{due: map[string]bool{}, last: map[string]int64{}}
	h.tunes.mu.Lock()
	defer h.tunes.mu.Unlock()
	near, all, err := h.closeness(ctx)
	if err != nil {
		h.Log.Warn("songs", "err", err)
		return out
	}
	song := make(map[string]bool, len(all))
	for _, id := range all {
		song[id] = true
	}
	var votes []rank.Vote
	sign := t0(now) + t0(h.tunes.at)
	_ = h.Vault.With(func(db *sql.DB) error {
		rows, err := db.QueryContext(ctx, `SELECT m.item, m.what, m.at, coalesce(s.at, 0), coalesce(s.times, 0) FROM marks m LEFT JOIN shown s ON s.item = m.item ORDER BY m.at DESC, m.item`)
		if err != nil {
			return err
		}
		defer rows.Close()
		type seen struct{ up, last, times int64 }
		m := map[string]seen{}
		for rows.Next() {
			var id, what string
			var at, shown, times int64
			if rows.Scan(&id, &what, &at, &shown, &times) != nil || !song[id] && !strings.HasPrefix(id, "lib-") {
				continue
			}
			x := m[id]
			x.last, x.times = max(x.last, at, shown), times
			switch what {
			case "up":
				x.up = at
			case "seen":
				out.last[id] = at
			}
			m[id] = x
			if w := map[string]float64{"up": 1, "save": 0.8, "down": -1.2}[what]; w != 0 && len(votes) < 400 {
				// Taste in songs changes slowly: half of it is left after half a year.
				votes = append(votes, rank.Vote{ID: id, W: w * max(0.35, math.Pow(0.5, float64(now.Unix()-at)/(180*86400)))})
				sign += fmt.Sprint(id, what)
			}
		}
		for id, x := range m {
			wait := min(backMost, backAfter<<min(5, max(0, x.times-1)))
			if x.up > 0 && now.Sub(time.Unix(x.last, 0)) >= wait {
				out.due[id] = true
			}
		}
		return rows.Err()
	})
	if h.tunes.sign != sign {
		h.tunes.sign, h.tunes.pull, h.tunes.like = sign, map[string]float64{}, map[string]string{}
		if len(votes) > 0 {
			for _, id := range all {
				h.tunes.pull[id], h.tunes.like[id] = near.Pull(id, votes)
			}
		}
	}
	out.pull, out.like = h.tunes.pull, h.tunes.like
	return out
}

func t0(t time.Time) string { return t.Format("0102T") }

// factors is the taste in songs the way the ranking wants it.
func (s songTaste) factors() map[string]float64 {
	out := make(map[string]float64, len(s.pull))
	for id, p := range s.pull {
		out[id] = rank.Factor(p)
	}
	return out
}

/* ----------------------------------------------------- finding out and finding new ones -- */

// RunSongs asks for the songs around every song in the feed, a few at a time, until ctx ends.
func (h *Hub) RunSongs(ctx context.Context) {
	for {
		wait := 5 * time.Minute
		if err := h.learnSongs(ctx, 150); err != nil && ctx.Err() == nil {
			h.Log.Info("songs: stopped for now", "err", err)
			wait = time.Hour
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (h *Hub) learnSongs(ctx context.Context, most int) error {
	rows, err := h.DB.QueryContext(ctx, `SELECT DISTINCT i.yt FROM items i LEFT JOIN alike_asked a ON a.yt = i.yt WHERE i.kind = 'song' AND i.yt <> '' AND i.fit = 1 AND coalesce(a.at, 0) < ? ORDER BY i.added DESC LIMIT ?`, time.Now().AddDate(0, 0, -60).Unix(), most)
	if err != nil {
		return err
	}
	var todo []string
	for rows.Next() {
		var yt string
		if err := rows.Scan(&yt); err != nil {
			rows.Close()
			return err
		}
		todo = append(todo, yt)
	}
	rows.Close()
	if len(todo) == 0 || !Online(ctx) {
		return nil
	}
	missed := 0
	for _, yt := range todo {
		_, err := h.around(ctx, yt)
		var code safehttp.StatusError
		switch {
		case err == nil:
			missed = 0
		case ctx.Err() != nil:
			return ctx.Err()
		case errors.As(err, &code) && (code == 403 || code == 429):
			return err
		default:
			// One song without an answer is nothing. Several in a row mean it's no use asking.
			if missed++; missed == 4 {
				return err
			}
		}
	}
	h.forgetSongs()
	return nil
}

// meet asks right away about a song that plays and wasn't asked about yet, so what follows fits it.
func (h *Hub) meet(ctx context.Context, i store.Item) {
	var one int
	if h.Guest || i.YT == "" || h.DB.QueryRowContext(ctx, `SELECT 1 FROM alike_asked WHERE yt = ?`, i.YT).Scan(&one) == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := h.around(ctx, i.YT); err == nil {
		h.forgetSongs()
	}
}

func (h *Hub) forgetSongs() {
	h.tunes.mu.Lock()
	h.tunes.at = time.Time{}
	h.tunes.mu.Unlock()
}

// around asks for the songs played around one, and keeps the answer.
func (h *Hub) around(ctx context.Context, yt string) ([]fetch.Tune, error) {
	l, err := h.Fetch.Alike(ctx, yt)
	if err != nil {
		return nil, err
	}
	tx, err := h.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM alike WHERE yt = ?`, yt); err != nil {
		return nil, err
	}
	for k, t := range l {
		if _, err := tx.ExecContext(ctx, `INSERT INTO alike (yt, place, other, title, by, views, likes, len) VALUES (?,?,?,?,?,?,?,?)`, yt, k, t.YT, t.Title, t.By, t.Views, t.Likes, t.Len); err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO alike_asked (yt, at, n) VALUES (?, unixepoch(), ?) ON CONFLICT DO UPDATE SET at = excluded.at, n = excluded.n`, yt, len(l)); err != nil {
		return nil, err
	}
	return l, tx.Commit()
}

// moreSongs brings in songs that aren't here yet and are played around the ones the owner likes.
// With an id it looks around that song only.
func (h *Hub) moreSongs(ctx context.Context, only string, most int) (added int, err error) {
	if !h.finding.TryLock() {
		return 0, nil
	}
	defer h.finding.Unlock()
	var today int
	if err := h.DB.QueryRowContext(ctx, `SELECT count(*) FROM items WHERE kind = 'song' AND source IS NULL AND why LIKE ? AND added > ?`, foundWhy+"%", time.Now().Add(-24*time.Hour).Unix()).Scan(&today); err != nil {
		return 0, err
	}
	most = min(most, foundADay-today)
	if most <= 0 {
		return 0, nil
	}
	m, err := h.Marks(ctx)
	if err != nil {
		return 0, nil // locked: what's liked isn't known
	}
	have := map[string]bool{}
	songs, err := h.DB.Items(ctx, `WHERE kind = 'song'`)
	if err != nil {
		return 0, err
	}
	for _, i := range songs {
		have[i.YT] = true
		have[plainTitle(i)] = true
	}
	type found struct {
		fetch.Tune
		s     float64
		from  store.Item
		close float64
	}
	by := map[string]*found{}
	for _, i := range songs {
		v := m.Votes[i.ID]
		if i.YT == "" || v == "" && !slices.Contains(m.Saved, i.ID) || only != "" && v != "down" && i.ID != only {
			continue
		}
		rows, err := h.DB.QueryContext(ctx, `SELECT place, other, title, by, views, likes, len FROM alike WHERE yt = ? AND place > 0`, i.YT)
		if err != nil {
			return 0, err
		}
		for rows.Next() {
			var t fetch.Tune
			var place int
			if err := rows.Scan(&place, &t.YT, &t.Title, &t.By, &t.Views, &t.Likes, &t.Len); err != nil {
				rows.Close()
				return 0, err
			}
			f := by[t.YT]
			if f == nil {
				f = &found{Tune: t}
				by[t.YT] = f
			}
			w := 1 / (1 + float64(place)/12)
			if v == "down" {
				f.s -= 1.2 * w
				continue
			}
			if f.s += w; w > f.close {
				f.close, f.from = w, i
			}
		}
		rows.Close()
	}
	l := slices.DeleteFunc(slices.Collect(maps.Values(by)), func(f *found) bool {
		return f.s <= 0.35 || f.from.ID == "" || have[f.YT] || have[plainTitle(store.Item{Kind: "song", YT: f.YT, Title: f.Title, By: f.By})] || !worth(f.Tune)
	})
	slices.SortFunc(l, func(a, b *found) int {
		if a.s != b.s {
			return int(math.Copysign(1, b.s-a.s))
		}
		return strings.Compare(a.YT, b.YT)
	})
	sung := map[string]int{}
	for _, f := range l {
		if added == most || ctx.Err() != nil {
			break
		}
		if sung[f.By] > 0 {
			continue
		}
		date, ok, err := h.Fetch.Playable(ctx, f.YT)
		if err != nil {
			return added, err
		}
		if !ok {
			continue
		}
		title, _ := tidy(f.from)
		i := store.Item{Kind: "song", Topic: f.from.Topic, Title: f.Title, By: f.By, Site: "YouTube", URL: "https://youtube.com/watch?v=" + f.YT, YT: f.YT, Date: date.Unix(),
			Img: "https://i.ytimg.com/vi/" + f.YT + "/hq720.jpg", W: 1280, H: 720, Views: f.Views, Likes: f.Likes, Len: f.Len}
		i.ID = store.ID(store.Canonical(i.URL))
		if err := h.bring(ctx, i, foundWhy+title+".", false); err != nil {
			return added, err
		}
		if _, err := h.around(ctx, f.YT); err != nil {
			h.Log.Info("songs: nothing around a new one", "err", err)
		}
		sung[f.By]++
		added++
	}
	if added > 0 {
		h.forgetSongs()
	}
	return added, nil
}

// worth says whether a song is good enough to bring in: a real song, that many people played and liked.
func worth(t fetch.Tune) bool {
	return t.Len >= 80 && t.Len <= 540 && !made.MatchString(t.Title) && t.Views >= 1_000_000 && float64(t.Likes) >= 0.003*float64(t.Views)
}

func plainTitle(i store.Item) string {
	t, _ := tidy(i)
	t = strings.ToLower(strings.Trim(round.ReplaceAllString(t, ""), edge))
	for _, sep := range []string{"|", " - ", " ft", " feat"} {
		t, _, _ = strings.Cut(t, sep)
	}
	return strings.TrimSpace(t)
}

/* ------------------------------------------------------------------------- what comes next -- */

// After says what plays when something ends. It's always the hub's own choice.
func (h *Hub) After(ctx context.Context, id string, n int) ([]View, error) {
	i, err := h.DB.Item(ctx, id)
	if err != nil {
		if strings.HasPrefix(id, "lib-") {
			return []View{}, nil
		}
		return nil, err
	}
	switch i.Kind {
	case "song":
		return h.afterSong(ctx, i, n)
	case "video", "film", "episode", "short", "post":
		return h.afterVideo(ctx, i, n)
	}
	return []View{}, nil
}

type next struct {
	v View
	s float64
}

// inTurn picks the best ones in turn, so the same maker or topic doesn't come up again and again.
func inTurn(l []next, first View, n int, topics float64) []View {
	out := []View{}
	by, topic, last := map[string]int{first.By: 1}, map[string]int{}, first.By
	for len(out) < n && len(l) > 0 {
		best, at := -1.0, 0
		for k, x := range l {
			s := x.s * math.Pow(0.6, float64(by[x.v.By])) * math.Pow(topics, float64(topic[x.v.Topic]))
			if x.v.By == last {
				s *= 0.3
			}
			if s > best {
				best, at = s, k
			}
		}
		v := l[at].v
		out, last = append(out, v), v.By
		by[v.By]++
		topic[v.Topic]++
		l = slices.Delete(l, at, at+1)
	}
	return out
}

func (h *Hub) afterSong(ctx context.Context, i store.Item, n int) ([]View, error) {
	now := time.Now()
	h.meet(ctx, i)
	st := h.songTaste(ctx, now)
	h.tunes.mu.Lock()
	near, _, err := h.closeness(ctx)
	h.tunes.mu.Unlock()
	if err != nil {
		return nil, err
	}
	items, err := h.DB.Items(ctx, `WHERE kind = 'song' AND `+ready)
	if err != nil {
		return nil, err
	}
	ts, err := h.topics(ctx)
	if err != nil {
		return nil, err
	}
	m, _ := h.Marks(ctx)
	taste := rank.Taste{Item: st.factors()}
	r := newRand(uint64(now.UnixNano()))
	had := map[string]bool{sameSong(i): true}
	var l []next
	for _, x := range items {
		if x.ID == i.ID || m.Votes[x.ID] == "down" || slices.Contains(m.Muted, x.Topic) || ts[x.Topic].Slot == "" || ts[x.Topic].Weight <= 0 || now.Unix()-st.last[x.ID] < 3*3600 {
			continue
		}
		c := near.Close(i.ID, x.ID)
		if !near.Knows(i.ID) && x.Topic == i.Topic {
			c = max(c, 0.25)
		}
		// How old a song is doesn't matter here.
		s := math.Pow(rank.Score(rank.Thing{ID: x.ID, Kind: "song", Date: now, Views: x.Views, Likes: x.Likes}, taste, now, r), 0.6)
		l = append(l, next{h.view(x, ts, false), s * math.Exp(5*c)})
	}
	slices.SortFunc(l, func(a, b next) int { return int(math.Copysign(1, b.s-a.s)) })
	l = slices.DeleteFunc(l, func(x next) bool {
		// The video, the words and the live take are one song.
		k := sameSong(store.Item{Kind: "song", YT: x.v.YT, Topic: x.v.Topic, Title: x.v.Title, By: x.v.By})
		if k != "" && had[k] {
			return true
		}
		had[k] = true
		return false
	})
	return inTurn(l[:min(len(l), 120)], h.view(i, ts, false), n, 1), nil
}

func (h *Hub) afterVideo(ctx context.Context, i store.Item, n int) ([]View, error) {
	pool, views, err := h.pool(ctx, &line{})
	if err != nil {
		return nil, err
	}
	near := map[string]float64{}
	if l, _, err := h.Similar(ctx, i.ID, 30); err == nil {
		for k, v := range l {
			near[v.ID] = 1 - float64(k)/30
		}
	}
	now := time.Now()
	taste, r := h.taste(ctx), newRand(uint64(now.UnixNano()))
	var l []next
	for _, t := range pool {
		if t.ID == i.ID || !slices.Contains([]string{"video", "film", "episode"}, t.Kind) || views[t.ID].YT == "" && views[t.ID].Src == "" {
			continue
		}
		s := rank.Score(t, taste, now, r) * max(0.2, t.Weight) * map[string]float64{rank.Like: 1, rank.Surprise: 0.7, rank.New: 0.35}[t.Slot] * (1 + 2*near[t.ID])
		if w, ok := taste.Topic[t.Topic]; ok {
			s *= w
		}
		if t.Topic == i.Topic {
			s *= 1.8
		}
		l = append(l, next{views[t.ID], s})
	}
	first := View{By: i.By, Topic: i.Topic}
	return inTurn(l, first, n, 0.72), nil
}

func (h *Hub) songRoutes(on route2) {
	on("GET /api/after/{id}", func(w http.ResponseWriter, r *http.Request) error {
		id, n := r.PathValue("id"), min(max(num(r, "n", 12), 1), 30)
		l, err := kept(h, "after "+id, func() ([]View, error) { return h.After(r.Context(), id, n) })
		if err != nil {
			return err
		}
		return reply(w, map[string]any{"items": l})
	})
}

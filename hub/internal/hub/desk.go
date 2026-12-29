package hub

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/NandishwarSingh/nexus/hub/internal/graph"
	"github.com/NandishwarSingh/nexus/hub/internal/library"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// What an assistant can do here, beyond reading. Everything that changes something goes through change.

/* ------------------------------------------------------------------- the map -- */

// NewLink ties a thing to another one. Source is where it says so.
type NewLink struct {
	To     string `json:"to" jsonschema:"the name of the other thing; it has to be on the map already"`
	How    string `json:"how" jsonschema:"what joins them, in a few plain words that read from the first to the second"`
	Source string `json:"source" jsonschema:"the web address that says so, or the id of an item here in square brackets"`
}

func between(s, what string, least, most int) (string, error) {
	s = strings.Join(strings.Fields(s), " ")
	if n := utf8.RuneCountInString(s); n < least || n > most {
		return "", fmt.Errorf("%s has to be %d to %d letters long", what, least, most)
	}
	return s, nil
}

// proof turns what was given as evidence into an address, and refuses what isn't any.
func (h *Hub) proof(ctx context.Context, s string) (string, error) {
	s = strings.TrimSpace(s)
	if id, ok := strings.CutPrefix(strings.TrimSuffix(s, "]"), "["); ok {
		i, err := h.DB.Item(ctx, id)
		if err != nil {
			return "", fmt.Errorf("there is no item %s to prove it with", s)
		}
		return i.URL, nil
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !strings.Contains(u.Host, ".") || len(s) > 2000 {
		return "", errors.New("every link needs a source: the web address that says so, or the id of an item here in square brackets")
	}
	return s, nil
}

// exactly finds a thing by its whole name.
func (h *Hub) exactly(ctx context.Context, name string) (id, label string) {
	// Two different things can share a name. The one with a topic comes first, then the best connected.
	_ = h.DB.QueryRowContext(ctx, `SELECT id, label FROM nodes WHERE label = ? COLLATE NOCASE ORDER BY topic IN ('', '-'), (SELECT count(*) FROM links WHERE a = nodes.id OR b = nodes.id) DESC, id LIMIT 1`, name).Scan(&id, &label)
	return
}

var kindOf = regexp.MustCompile(`^[\p{L} -]{2,24}$`)

// AddThing puts a thing on the map, or ties one that's there to others.
func (h *Hub) AddThing(ctx context.Context, who, name, kind, about string, links []NewLink) (string, int64, error) {
	name, err := between(name, "the name", 2, 80)
	if err != nil {
		return "", 0, err
	}
	if about, err = between(about, "what it is", 0, 200); err != nil {
		return "", 0, err
	}
	if kind = cmp.Or(strings.TrimSpace(kind), "Thing"); !kindOf.MatchString(kind) {
		return "", 0, errors.New("the kind is one or two words, such as Person or Film")
	}
	if len(links) == 0 || len(links) > 20 {
		return "", 0, errors.New("a thing needs at least one link to something else, and 20 at most")
	}
	now := time.Now().Unix()
	var do, back []Step
	made := map[string]string{}
	node := func(name, kind, about string) string {
		if id, _ := h.exactly(ctx, name); id != "" {
			return id
		}
		if id := made[strings.ToLower(name)]; id != "" {
			return id
		}
		id := "a-" + store.ID("thing", strings.ToLower(name))
		made[strings.ToLower(name)] = id
		do = append(do, step(`INSERT INTO nodes (id, label, kind, about) VALUES (?, ?, ?, ?)`, id, name, strings.ToUpper(kind[:1])+kind[1:], about))
		back = append(back, step(`DELETE FROM nodes WHERE id = ? AND NOT EXISTS (SELECT 1 FROM links WHERE a = nodes.id OR b = nodes.id)`, id))
		return id
	}
	a := node(name, kind, about)
	var ties []Step
	for _, l := range links {
		to, err := between(l.To, "the name of the other thing", 2, 80)
		if err != nil {
			return "", 0, err
		}
		how, err := between(l.How, "what joins them", 3, 160)
		if err != nil {
			return "", 0, err
		}
		source, err := h.proof(ctx, l.Source)
		if err != nil {
			return "", 0, err
		}
		b, _ := h.exactly(ctx, to)
		if b == "" {
			if strings.EqualFold(to, name) {
				return "", 0, errors.New("a thing can't be tied to itself")
			}
			return "", 0, fmt.Errorf("%q isn't on the map yet and has to be added first", to)
		}
		if a == b {
			return "", 0, errors.New("a thing can't be tied to itself")
		}
		do = append(do, step(`INSERT INTO links (a, b, how, source, found) VALUES (?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, a, b, how, source, now))
		ties = append(ties, step(`DELETE FROM links WHERE a = ? AND b = ? AND how = ?`, a, b, how))
	}
	var to []string
	for _, l := range links {
		to = append(to, l.To)
	}
	say := fmt.Sprintf("Tied %s to %s on the map", name, strings.Join(to, ", "))
	// The links go before the things they hang on.
	id, err := h.change(ctx, who, "map_add", say, do, append(ties, back...))
	if err != nil {
		return "", 0, err
	}
	return say, id, h.remap(ctx)
}

// remap reads the map again and ties what's here to its new names.
func (h *Hub) remap(ctx context.Context) error {
	if err := h.Graph.Reload(ctx); err != nil {
		return err
	}
	return h.DB.SetMeta(ctx, "mentioned", "0")
}

// ChangeLink puts a link another way, or takes it off the map when neither how nor source is given.
func (h *Hub) ChangeLink(ctx context.Context, who, from, to, was, how, source string) (string, int64, error) {
	a, la := h.exactly(ctx, strings.TrimSpace(from))
	b, lb := h.exactly(ctx, strings.TrimSpace(to))
	if a == "" || b == "" {
		return "", 0, errors.New("both things have to be on the map, by their whole names")
	}
	rows, err := h.DB.QueryContext(ctx, `SELECT a, b, how, source, found FROM links WHERE (a = ? AND b = ? OR a = ? AND b = ?) AND (? = '' OR how = ?)`, a, b, b, a, was, was)
	if err != nil {
		return "", 0, err
	}
	type link struct {
		a, b, how, source string
		found             int64
	}
	var l []link
	for rows.Next() {
		var x link
		if err := rows.Scan(&x.a, &x.b, &x.how, &x.source, &x.found); err != nil {
			rows.Close()
			return "", 0, err
		}
		l = append(l, x)
	}
	rows.Close()
	if len(l) == 0 {
		return "", 0, errors.New("there is no such link between the two")
	}
	if len(l) > 1 {
		var all []string
		for _, x := range l {
			all = append(all, fmt.Sprintf("%q", x.how))
		}
		return "", 0, fmt.Errorf("several links join the two, so say which: %s", strings.Join(all, ", "))
	}
	x := l[0]
	do := []Step{step(`DELETE FROM links WHERE a = ? AND b = ? AND how = ?`, x.a, x.b, x.how)}
	back := []Step{step(`INSERT INTO links (a, b, how, source, found) VALUES (?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, x.a, x.b, x.how, x.source, x.found)}
	say := fmt.Sprintf("Took the link %q between %s and %s off the map", x.how, la, lb)
	if how != "" || source != "" {
		how, err := between(cmp.Or(how, x.how), "what joins them", 3, 160)
		if err != nil {
			return "", 0, err
		}
		if source != "" {
			if source, err = h.proof(ctx, source); err != nil {
				return "", 0, err
			}
		}
		do = append(do, step(`INSERT INTO links (a, b, how, source, found) VALUES (?, ?, ?, ?, ?)`, x.a, x.b, how, cmp.Or(source, x.source), time.Now().Unix()))
		back = append([]Step{step(`DELETE FROM links WHERE a = ? AND b = ? AND how = ?`, x.a, x.b, how)}, back...)
		say = fmt.Sprintf("Changed the link between %s and %s to %q", la, lb, how)
	}
	id, err := h.change(ctx, who, "map_change", say, do, back)
	if err != nil {
		return "", 0, err
	}
	return say, id, h.Graph.Reload(ctx)
}

// RemoveThing takes a thing off the map, with its links.
func (h *Hub) RemoveThing(ctx context.Context, who, name string) (string, int64, error) {
	id, label := h.exactly(ctx, strings.TrimSpace(name))
	if id == "" {
		return "", 0, fmt.Errorf("%q isn't on the map", name)
	}
	var kind, about, img, topic, page string
	var looked int64
	if err := h.DB.QueryRowContext(ctx, `SELECT kind, about, img, topic, looked, wd FROM nodes WHERE id = ?`, id).Scan(&kind, &about, &img, &topic, &looked, &page); err != nil {
		return "", 0, err
	}
	var n int
	_ = h.DB.QueryRowContext(ctx, `SELECT count(*) FROM topics WHERE node = ? AND weight > 0`, id).Scan(&n)
	if n > 0 {
		return "", 0, fmt.Errorf("a topic the owner follows starts at %s, so it stays", label)
	}
	back := []Step{step(`INSERT INTO nodes (id, label, kind, about, img, topic, looked, wd) VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, id, label, kind, about, img, topic, looked, page)}
	rows, err := h.DB.QueryContext(ctx, `SELECT a, b, how, source, found FROM links WHERE a = ? OR b = ?`, id, id)
	if err != nil {
		return "", 0, err
	}
	for rows.Next() {
		var a, b, how, source string
		var found int64
		if err := rows.Scan(&a, &b, &how, &source, &found); err != nil {
			rows.Close()
			return "", 0, err
		}
		back = append(back, step(`INSERT INTO links (a, b, how, source, found) SELECT ?, ?, ?, ?, ? WHERE (SELECT count(*) FROM nodes WHERE id IN (?, ?)) = 2 ON CONFLICT DO NOTHING`, a, b, how, source, found, a, b))
	}
	rows.Close()
	say := fmt.Sprintf("Took %s off the map, with %s", label, count(len(back)-1, "link", "links"))
	c, err := h.change(ctx, who, "map_change", say, []Step{step(`DELETE FROM nodes WHERE id = ?`, id)}, back)
	if err != nil {
		return "", 0, err
	}
	return say, c, h.remap(ctx)
}

// GrowThing looks one thing up on Wikidata right away, and puts it on the map first when it isn't there.
func (h *Hub) GrowThing(ctx context.Context, who, name string) (string, int64, error) {
	name, err := between(name, "the name", 2, 80)
	if err != nil {
		return "", 0, err
	}
	id, label := h.exactly(ctx, name)
	fresh := id == ""
	if fresh {
		id, label = "a-"+store.ID("thing", strings.ToLower(name)), name
		if _, err := h.DB.ExecContext(ctx, `INSERT INTO nodes (id, label, kind) VALUES (?, ?, 'Thing')`, id, label); err != nil {
			return "", 0, err
		}
		if err := h.Graph.Reload(ctx); err != nil {
			return "", 0, err
		}
	}
	var wasLooked int64
	var wasAbout, wasPage string
	if !fresh {
		if err := h.DB.QueryRowContext(ctx, `SELECT looked, about, wd FROM nodes WHERE id = ?`, id).Scan(&wasLooked, &wasAbout, &wasPage); err != nil {
			return "", 0, err
		}
	}
	since := time.Now().Unix()
	n, err := h.Graph.Look(ctx, id)
	if fresh && (err != nil || n == 0) {
		_, e := h.DB.ExecContext(ctx, `DELETE FROM nodes WHERE id = ? AND NOT EXISTS (SELECT 1 FROM links WHERE a = nodes.id OR b = nodes.id)`, id)
		err = errors.Join(err, e, h.Graph.Reload(ctx))
	}
	if err != nil {
		return "", 0, err
	}
	if n == 0 {
		if n, _ := h.Graph.Get(id); n.Wikidata == "" {
			return fmt.Sprintf("It isn't clear which Wikidata page is about %s, so it was left alone.", label), 0, nil
		}
		return fmt.Sprintf("Wikidata has nothing new about %s.", label), 0, nil
	}
	back := []Step{step(`DELETE FROM links WHERE a = ? AND found >= ? AND source LIKE 'https://www.wikidata.org/%'`, id, since),
		step(`DELETE FROM nodes WHERE topic = '' AND looked = 0 AND id LIKE 'Q%' AND NOT EXISTS (SELECT 1 FROM links WHERE a = nodes.id OR b = nodes.id)`)}
	if fresh {
		back = append(back, step(`DELETE FROM nodes WHERE id = ? AND NOT EXISTS (SELECT 1 FROM links WHERE a = nodes.id OR b = nodes.id)`, id))
	} else {
		back = append(back, step(`UPDATE nodes SET looked = ?, about = ?, wd = ? WHERE id = ?`, wasLooked, wasAbout, wasPage, id))
	}
	say := fmt.Sprintf("Looked up %s and added %s", label, count(n, "link", "links"))
	c, err := h.change(ctx, who, "map_grow", say, nil, back)
	if err != nil {
		return "", 0, err
	}
	return say, c, h.remap(ctx)
}

/* ------------------------------------------------------------------ the feed -- */

// Query narrows a search down. Empty fields ask nothing.
type Query struct {
	Text, Kind, Topic, From, Sort string
	Since, Until                  time.Time
	At, N                         int
}

// Search finds items by words, topic, maker and day, and says how many there are in all.
func (h *Hub) Search(ctx context.Context, q Query) ([]View, int, error) {
	where, args := []string{`1 = 1`}, []any{}
	add := func(s string, a ...any) { where, args = append(where, s), append(args, a...) }
	if q.Kind != "" {
		add(`kind = ?`, q.Kind)
	}
	if q.Topic != "" {
		add(`(topic = ? OR topic IN (SELECT id FROM topics WHERE name = ? COLLATE NOCASE))`, q.Topic, q.Topic)
	}
	if q.From != "" {
		like := "%" + strings.NewReplacer("%", "", "_", "").Replace(q.From) + "%"
		add(`(items.by LIKE ? OR site LIKE ? OR source IN (SELECT id FROM sources WHERE title LIKE ?))`, like, like, like)
	}
	if !q.Since.IsZero() {
		add(`date >= ?`, q.Since.Unix())
	}
	if !q.Until.IsZero() {
		add(`date < ?`, q.Until.Unix())
	}
	order := map[string]string{"": "date DESC", "new": "date DESC", "old": "date", "liked": "likes DESC, date DESC", "watched": "views DESC, date DESC"}[q.Sort]
	if order == "" {
		return nil, 0, errors.New("sort by new, old, liked or watched")
	}
	try := func(match string) ([]View, int, error) {
		join, w, a := "", where, args
		if match != "" {
			join, w, a = `JOIN items_fts f ON f.rowid = items.rowid `, append([]string{`items_fts MATCH ?`}, where...), append([]any{match}, args...)
			if q.Sort == "" {
				order = `bm25(items_fts, 8, 3, 2, 1, 4)`
			}
		}
		cond := join + `WHERE ` + strings.Join(w, " AND ")
		var total int
		if err := h.DB.QueryRowContext(ctx, `SELECT count(*) FROM (SELECT rowid, * FROM items WHERE fit = 1) AS items `+cond, a...).Scan(&total); err != nil {
			return nil, 0, err
		}
		l, err := h.list(ctx, cond+` ORDER BY `+order+` LIMIT ? OFFSET ?`, append(slices.Clone(a), min(max(q.N, 1), 50), max(q.At, 0))...)
		return l, total, err
	}
	if strings.TrimSpace(q.Text) == "" {
		return try("")
	}
	for _, loose := range []bool{false, true} {
		m := store.Match(q.Text, loose)
		if m == "" {
			break
		}
		if l, n, err := try(m); err != nil || n > 0 {
			return l, n, err
		}
	}
	return []View{}, 0, nil
}

// Similar finds what's closest to an item: things that name the same people and works, share its words, or come from the same maker.
func (h *Hub) Similar(ctx context.Context, id string, n int) ([]View, map[string]string, error) {
	i, err := h.DB.Item(ctx, id)
	if err != nil {
		return nil, nil, errors.New("no item with that id")
	}
	score, because := map[string]float64{}, map[string]string{}
	give := func(id string, s float64, why string) {
		if id == i.ID {
			return
		}
		if score[id] == 0 || s > 1 && !strings.HasPrefix(because[id], "both name") {
			because[id] = why
		}
		score[id] += s
	}
	rows, err := h.DB.QueryContext(ctx, `SELECT m.item, n.label, (SELECT count(*) FROM mentions WHERE node = m.node) FROM mentions m JOIN nodes n ON n.id = m.node JOIN items i ON i.id = m.item AND i.fit = 1 WHERE m.node IN (SELECT node FROM mentions WHERE item = ?)`, id)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var x, label string
		var often float64
		if err := rows.Scan(&x, &label, &often); err != nil {
			rows.Close()
			return nil, nil, err
		}
		// A name that few things share says more than one that's everywhere.
		give(x, 6/(2+often/8), "both name "+label)
	}
	rows.Close()
	if m := store.Match(i.Title, true); m != "" {
		l, err := h.list(ctx, `JOIN items_fts f ON f.rowid = items.rowid WHERE items_fts MATCH ? ORDER BY bm25(items_fts, 8, 3, 2, 1, 4) LIMIT 30`, m)
		if err != nil {
			return nil, nil, err
		}
		for k, v := range l {
			s := 1.5 * (1 - float64(k)/30)
			if v.Topic == i.Topic {
				s += 0.6
			}
			give(v.ID, s, "much the same words")
		}
	}
	l, err := h.list(ctx, `WHERE items.by = ? AND topic = ? ORDER BY date DESC LIMIT 8`, i.By, i.Topic)
	if err != nil {
		return nil, nil, err
	}
	for _, v := range l {
		give(v.ID, 0.7, "from the same maker")
	}
	ids := make([]string, 0, len(score))
	for x := range score {
		ids = append(ids, x)
	}
	slices.SortFunc(ids, func(a, b string) int { return cmp.Or(cmp.Compare(score[b], score[a]), strings.Compare(a, b)) })
	out, err := h.Views(ctx, ids[:min(len(ids), n)])
	return out, because, err
}

// LetIn brings in something the door turned away, and ThrowOut takes something out of the feed.
func (h *Hub) LetIn(ctx context.Context, who, id string) (string, int64, error) {
	return h.judged(ctx, who, id, "let_in", "Let in", `UPDATE items SET let = 1, fit = 1, refused = '' WHERE id = ?`, id)
}

func (h *Hub) ThrowOut(ctx context.Context, who, id, why string) (string, int64, error) {
	why, err := between(why, "the reason", 3, 80)
	if err != nil {
		return "", 0, err
	}
	return h.judged(ctx, who, id, "throw_out", "Threw out", `UPDATE items SET let = 0, fit = 0, opinion = ?, refused = ? WHERE id = ? AND mine = 0`, why, why, id)
}

func (h *Hub) judged(ctx context.Context, who, id, tool, did, do string, args ...any) (string, int64, error) {
	var title, opinion, refused string
	var fit, let, mine int
	if err := h.DB.QueryRowContext(ctx, `SELECT title, fit, let, mine, opinion, refused FROM items WHERE id = ?`, id).Scan(&title, &fit, &let, &mine, &opinion, &refused); err != nil {
		return "", 0, errors.New("no item with that id")
	}
	if mine == 1 {
		return "", 0, errors.New("the owner added that one, so it stays")
	}
	say := fmt.Sprintf("%s %q", did, title)
	c, err := h.change(ctx, who, tool, say, []Step{step(do, args...)}, []Step{step(`UPDATE items SET fit = ?, let = ?, opinion = ?, refused = ? WHERE id = ?`, fit, let, opinion, refused, id)})
	return say, c, err
}

// AddPage reads a page or a video and puts it in the feed.
func (h *Hub) AddPage(ctx context.Context, who, raw, topic string) (View, int64, error) {
	if topic != "" {
		t, err := h.topic(ctx, topic)
		if err != nil {
			return View{}, 0, err
		}
		topic = t.ID
	}
	id := store.ID(store.Canonical(raw))
	var kept, mine, fit int
	var refused, readState, why string
	had := h.DB.QueryRowContext(ctx, `SELECT kept, mine, fit, refused, read_state, why FROM items WHERE id = ?`, id).Scan(&kept, &mine, &fit, &refused, &readState, &why) == nil
	v, err := h.AddLink(ctx, raw, topic)
	if err != nil {
		return View{}, 0, err
	}
	back := step(`DELETE FROM items WHERE id = ?`, v.ID)
	if had {
		back = step(`UPDATE items SET kept = ?, mine = ?, fit = ?, refused = ?, read_state = ?, why = ? WHERE id = ?`, kept, mine, fit, refused, readState, why, v.ID)
	}
	c, err := h.change(ctx, who, "add_page", fmt.Sprintf("Added %q", v.Title), []Step{step(`UPDATE items SET why = 'Your assistant added this.' WHERE id = ? AND source IS NULL`, v.ID)}, []Step{back})
	return v, c, err
}

/* --------------------------------------------------------- sources and topics -- */

type SourceView struct {
	ID    int64  `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
	URL   string `json:"url"`
	Topic string `json:"topic"`
	By    string `json:"by" jsonschema:"who chose it: owner, nexus or assistant"`
	In    int    `json:"in" jsonschema:"how many of its things are in the feed"`
	Out   int    `json:"out" jsonschema:"how many were turned away"`
	Last  string `json:"last,omitempty" jsonschema:"when it last answered"`
	Error string `json:"error,omitempty"`
	Off   bool   `json:"off,omitempty"`
}

// SourceList says where everything comes from and how each is doing.
func (h *Hub) SourceList(ctx context.Context, topic string, broken, off bool) ([]SourceView, error) {
	rows, err := h.DB.QueryContext(ctx, `SELECT s.id, s.kind, s.title, s.url, s.topic, s.found_by, s.last_ok, s.error, s.off, coalesce(sum(i.fit = 1), 0), coalesce(sum(i.fit = 0 AND i.refused <> 'It isn''t new any more'), 0)
		FROM sources s LEFT JOIN items i ON i.source = s.id WHERE (? = '' OR s.topic = ?) AND (? = 0 OR s.fails > 0) AND s.off <= ? GROUP BY s.id ORDER BY s.topic, s.title`, topic, topic, broken, off)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SourceView{}
	for rows.Next() {
		var s SourceView
		var last int64
		if err := rows.Scan(&s.ID, &s.Kind, &s.Title, &s.URL, &s.Topic, &s.By, &last, &s.Error, &s.Off, &s.In, &s.Out); err != nil {
			return nil, err
		}
		if last > 0 {
			s.Last = time.Unix(last, 0).Format("2006-01-02 15:04")
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// FindSources looks for places that publish about something: from what Wikidata knows, or on the page it is given.
func (h *Hub) FindSources(ctx context.Context, about string) ([]store.Source, string, error) {
	if strings.HasPrefix(about, "https://") || strings.HasPrefix(about, "http://") {
		l, err := h.Fetch.Feeds(ctx, about)
		return l, "", err
	}
	node, _ := h.exactly(ctx, about)
	l, what, err := h.SourcesFor(ctx, node, about)
	// Reddit costs the owner money and has its own short list.
	return slices.DeleteFunc(l, func(s store.Source) bool { return s.Kind == "reddit" }), what, err
}

func (h *Hub) topic(ctx context.Context, name string) (store.Topic, error) {
	ts, err := h.DB.Topics(ctx)
	if err != nil {
		return store.Topic{}, err
	}
	for _, t := range ts {
		if t.ID == name || strings.EqualFold(t.Name, name) {
			return t, nil
		}
	}
	return store.Topic{}, fmt.Errorf("there is no topic %q", name)
}

var addable = []string{"feed", "youtube", "podcast", "releases", "bluesky", "mastodon", "lemmy", "telegram", "commons", "arxiv", "github", "hncomments", "papers"}

// AddSource starts following a place and reads it once. What it brings still has to pass the quality check.
func (h *Hub) AddSource(ctx context.Context, who string, s store.Source) (string, SourceView, int64, error) {
	none := SourceView{}
	t, err := h.topic(ctx, s.Topic)
	if err != nil {
		return "", none, 0, err
	}
	if s.Kind == "reddit" {
		return "", none, 0, errors.New("the owner chose which communities on Reddit to follow, and wants no others")
	}
	if !slices.Contains(addable, s.Kind) {
		return "", none, 0, fmt.Errorf("the kind is one of %s", strings.Join(addable, ", "))
	}
	if s.URL = strings.TrimSpace(s.URL); len(s.URL) > 1000 || !strings.HasPrefix(s.URL, "https://") && !strings.HasPrefix(s.URL, "http://") && !strings.HasPrefix(s.URL, s.Kind+":") {
		return "", none, 0, errors.New("the address starts with https://, or with the kind and a colon")
	}
	if s.Title, err = between(s.Title, "the name", 2, 80); err != nil {
		return "", none, 0, err
	}
	for _, p := range []string{s.Must, s.Never} {
		if _, err := regexp.Compile(p); err != nil || len(p) > 1000 {
			return "", none, 0, errors.New("must and never are patterns, and one of them can't be read")
		}
	}
	var id int64
	var off, paused int
	var next int64
	var oldTopic string
	switch err := h.DB.QueryRowContext(ctx, `SELECT id, off, paused, next_at, topic FROM sources WHERE url = ?`, s.URL).Scan(&id, &off, &paused, &next, &oldTopic); {
	case err == nil && off == 0:
		return "", none, 0, errors.New("it's followed already")
	case err == nil:
		return h.sourced(ctx, who, id, "add_source", "Follows "+s.Title+" again", []Step{step(`UPDATE sources SET off = 0, paused = 0, next_at = 0, topic = ? WHERE id = ?`, t.ID, id)}, []Step{step(`UPDATE sources SET off = ?, paused = ?, next_at = ?, topic = ? WHERE id = ?`, off, paused, next, oldTopic, id)}, true)
	case !errors.Is(err, sql.ErrNoRows):
		return "", none, 0, err
	}
	if err := h.DB.QueryRowContext(ctx, `SELECT coalesce(max(id), 0) + 1 FROM sources`).Scan(&id); err != nil {
		return "", none, 0, err
	}
	return h.sourced(ctx, who, id, "add_source", fmt.Sprintf("Started following %s for %s", s.Title, t.Name),
		[]Step{step(`INSERT INTO sources (id, kind, url, title, topic, every, found_by, trial_until, must, never, since) VALUES (?, ?, ?, ?, ?, ?, 'assistant', ?, ?, ?, unixepoch())`, id, s.Kind, s.URL, s.Title, t.ID, cmp.Or(store.Every[s.Kind], 14400), time.Now().AddDate(0, 0, 14).Unix(), s.Must, s.Never)},
		// What it brought in stays, and needs its source.
		[]Step{step(`UPDATE sources SET off = 1, paused = 1 WHERE id = ?`, id), step(`DELETE FROM sources WHERE id = ? AND NOT EXISTS (SELECT 1 FROM items WHERE source = sources.id)`, id)}, true)
}

func (h *Hub) sourced(ctx context.Context, who string, id int64, tool, say string, do, back []Step, check bool) (string, SourceView, int64, error) {
	c, err := h.change(ctx, who, tool, say, do, back)
	if err != nil {
		return "", SourceView{}, 0, err
	}
	if check {
		err = h.Fetch.Check(ctx, id)
	} else {
		err = h.DB.Judge(ctx, id)
	}
	v, e := h.Source(ctx, id)
	return say, v, c, errors.Join(err, e)
}

func (h *Hub) Source(ctx context.Context, id int64) (SourceView, error) {
	l, err := h.SourceList(ctx, "", false, true)
	for _, s := range l {
		if s.ID == id {
			return s, nil
		}
	}
	return SourceView{}, cmp.Or(err, errors.New("no source with that number"))
}

// ChangeSource pauses a source, takes it up again, or changes what its titles must and must never say.
func (h *Hub) ChangeSource(ctx context.Context, who string, id int64, what, must, never string) (string, SourceView, int64, error) {
	s, err := h.Source(ctx, id)
	if err != nil {
		return "", s, 0, err
	}
	switch what {
	case "pause":
		var off, paused int
		if err := h.DB.QueryRowContext(ctx, `SELECT off, paused FROM sources WHERE id = ?`, id).Scan(&off, &paused); err != nil {
			return "", s, 0, err
		}
		return h.sourced(ctx, who, id, "change_source", "Paused "+s.Title, []Step{step(`UPDATE sources SET off = 1, paused = 1 WHERE id = ?`, id)}, []Step{step(`UPDATE sources SET off = ?, paused = ? WHERE id = ?`, off, paused, id)}, false)
	case "resume":
		var off, paused int
		var next int64
		if err := h.DB.QueryRowContext(ctx, `SELECT off, paused, next_at FROM sources WHERE id = ?`, id).Scan(&off, &paused, &next); err != nil {
			return "", s, 0, err
		}
		return h.sourced(ctx, who, id, "change_source", "Took up "+s.Title+" again", []Step{step(`UPDATE sources SET off = 0, paused = 0, next_at = 0 WHERE id = ?`, id)}, []Step{step(`UPDATE sources SET off = ?, paused = ?, next_at = ? WHERE id = ?`, off, paused, next, id)}, false)
	case "filter":
		if s.By == "owner" {
			return "", s, 0, errors.New("the owner's own list says what this source may bring, so that can't be changed here. It can be paused")
		}
		for _, p := range []string{must, never} {
			if _, err := regexp.Compile(p); err != nil || len(p) > 1000 {
				return "", s, 0, errors.New("must and never are patterns, and one of them can't be read")
			}
		}
		var m, n string
		if err := h.DB.QueryRowContext(ctx, `SELECT must, never FROM sources WHERE id = ?`, id).Scan(&m, &n); err != nil {
			return "", s, 0, err
		}
		return h.sourced(ctx, who, id, "change_source", "Changed what "+s.Title+" may bring", []Step{step(`UPDATE sources SET must = ?, never = ? WHERE id = ?`, must, never, id)}, []Step{step(`UPDATE sources SET must = ?, never = ? WHERE id = ?`, m, n, id)}, false)
	}
	return "", s, 0, errors.New("say pause, resume or filter")
}

// TryTopic makes a new topic without sources. It shows once something is in it.
func (h *Hub) TryTopic(ctx context.Context, who, name, about, because string) (store.Topic, int64, error) {
	none := store.Topic{}
	name, err := between(name, "the name", 3, 40)
	if err != nil {
		return none, 0, err
	}
	if about, err = between(about, "what it's about", 5, 200); err != nil {
		return none, 0, err
	}
	if because, err = between(because, "the reason", 0, 120); err != nil {
		return none, 0, err
	}
	if t, err := h.topic(ctx, name); err == nil && t.Weight > 0 {
		return none, 0, fmt.Errorf("%s is a topic already", t.Name)
	}
	id := "t-" + store.ID(strings.ToLower(name))[:8]
	var wasWeight float64
	var wasAbout string
	err = h.DB.QueryRowContext(ctx, `SELECT weight, about FROM topics WHERE id = ?`, id).Scan(&wasWeight, &wasAbout)
	had := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return none, 0, err
	}
	back := []Step{
		step(`UPDATE sources SET off = 1 WHERE topic = ?`, id), step(`UPDATE topics SET weight = 0 WHERE id = ?`, id),
		step(`DELETE FROM topics WHERE id = ? AND NOT EXISTS (SELECT 1 FROM items WHERE topic = topics.id) AND NOT EXISTS (SELECT 1 FROM sources WHERE topic = topics.id)`, id),
	}
	if had {
		back = []Step{step(`UPDATE topics SET weight = ?, about = ? WHERE id = ?`, wasWeight, wasAbout, id)}
	}
	node, _ := h.exactly(ctx, name)
	c, err := h.change(ctx, who, "add_topic", "Made the topic "+name,
		[]Step{step(`INSERT INTO topics (id, name, about, node, slot, because, since, place) VALUES (?, ?, ?, ?, 'new', ?, ?, 90) ON CONFLICT (id) DO UPDATE SET weight = 1, about = excluded.about`, id, name, about, node, because, time.Now().Unix())},
		back)
	if err != nil {
		return none, 0, err
	}
	t, err := h.topic(ctx, id)
	return t, c, err
}

// TurnTopic makes a topic come up more or less often, or stops it for now.
func (h *Hub) TurnTopic(ctx context.Context, who, name, how string) (string, int64, error) {
	t, err := h.topic(ctx, name)
	if err != nil {
		return "", 0, err
	}
	var was sql.NullFloat64
	var muted sql.NullBool
	err = h.Vault.With(func(db *sql.DB) error {
		_ = db.QueryRowContext(ctx, `SELECT v FROM prefs WHERE k = ?`, "weight:"+t.ID).Scan(&was)
		_ = db.QueryRowContext(ctx, `SELECT muted FROM topic_prefs WHERE topic = ?`, t.ID).Scan(&muted)
		return nil
	})
	if err != nil {
		return "", 0, err
	}
	weigh := func(by float64, say string) (string, int64, error) {
		back := []Step{locked(`DELETE FROM prefs WHERE k = ?`, "weight:"+t.ID)}
		if was.Valid {
			back = []Step{locked(`INSERT INTO prefs (k, v) VALUES (?, ?) ON CONFLICT (k) DO UPDATE SET v = excluded.v`, "weight:"+t.ID, fmt.Sprint(was.Float64))}
		}
		c, err := h.change(ctx, who, "change_topic", say, []Step{locked(`INSERT INTO prefs (k, v) VALUES (?, ?) ON CONFLICT (k) DO UPDATE SET v = excluded.v`, "weight:"+t.ID, fmt.Sprint(min(1.5, max(-2.1, was.Float64+by))))},
			back)
		return say, c, err
	}
	mute := func(on bool, say string) (string, int64, error) {
		set := `INSERT INTO topic_prefs (topic, muted) VALUES (?, ?) ON CONFLICT (topic) DO UPDATE SET muted = excluded.muted`
		back := []Step{locked(`DELETE FROM topic_prefs WHERE topic = ?`, t.ID)}
		if muted.Valid {
			back = []Step{locked(set, t.ID, muted.Bool)}
		}
		c, err := h.change(ctx, who, "change_topic", say, []Step{locked(set, t.ID, on)}, back)
		return say, c, err
	}
	switch how {
	case "more":
		return weigh(0.5, t.Name+" comes up more often")
	case "less":
		return weigh(-0.7, t.Name+" comes up less often")
	case "stop":
		return mute(true, "Stopped showing "+t.Name)
	case "start":
		return mute(false, "Shows "+t.Name+" again")
	}
	return "", 0, errors.New("say more, less, stop or start")
}

/* -------------------------------------------------------------- the owner's own -- */

// Score is how much the owner likes something: 1 is as much as anything else, 3 is the most.
type Score struct {
	Name  string  `json:"name"`
	Score float64 `json:"score"`
}

// Taste sums up what the owner likes, without saying what they opened.
func (h *Hub) Taste(ctx context.Context) (topics, makers, kinds []Score, err error) {
	if !h.Vault.State().Open {
		return nil, nil, nil, h.Vault.With(func(*sql.DB) error { return nil })
	}
	t := h.taste(ctx)
	ts, err := h.topics(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	sorted := func(m map[string]float64, most int) []Score {
		l := []Score{}
		for k, v := range m {
			if v > 0.98 && v < 1.02 {
				continue
			}
			l = append(l, Score{k, float64(int(v*100)) / 100})
		}
		slices.SortFunc(l, func(a, b Score) int { return cmp.Or(cmp.Compare(b.Score, a.Score), strings.Compare(a.Name, b.Name)) })
		return l[:min(len(l), most)]
	}
	named := map[string]float64{}
	for id, x := range ts {
		if x.Weight > 0 {
			w := x.Weight
			if v, ok := t.Topic[id]; ok {
				w *= v
			}
			named[x.Name] = w
		}
	}
	return sorted(named, 60), sorted(t.Source, 40), sorted(t.Kind, 20), nil
}

// Mine lists what the owner liked, saved, opened or skipped, the newest first.
func (h *Hub) Mine(ctx context.Context, what string, at, n int) ([]View, []string, error) {
	mark := map[string]string{"liked": "up", "saved": "save", "opened": "seen", "finished": "done", "skipped": "down"}[what]
	if mark == "" {
		return nil, nil, errors.New("say liked, saved, opened, finished or skipped")
	}
	var ids, when []string
	err := h.Vault.With(func(db *sql.DB) error {
		rows, err := db.QueryContext(ctx, `SELECT item, at FROM marks WHERE what = ? ORDER BY at DESC LIMIT ? OFFSET ?`, mark, min(max(n, 1), 100), max(at, 0))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var t int64
			if err := rows.Scan(&id, &t); err != nil {
				return err
			}
			ids, when = append(ids, id), append(when, time.Unix(t, 0).Format("2006-01-02 15:04"))
		}
		return rows.Err()
	})
	if err != nil {
		return nil, nil, err
	}
	l := []View{}
	var days []string
	for k, id := range ids {
		if v, err := h.Views(ctx, []string{id}); err == nil && len(v) == 1 {
			l, days = append(l, v[0]), append(days, when[k])
		}
	}
	return l, days, nil
}

// OwnNote is something the owner wrote under an item.
type OwnNote struct {
	Item string `json:"item"`
	Text string `json:"text"`
	At   string `json:"at"`
}

func (h *Hub) OwnNotes(ctx context.Context, at, n int) ([]OwnNote, error) {
	out := []OwnNote{}
	err := h.Vault.With(func(db *sql.DB) error {
		rows, err := db.QueryContext(ctx, `SELECT item, text, at FROM notes WHERE gone = 0 AND who = 'you' ORDER BY id DESC LIMIT ? OFFSET ?`, min(max(n, 1), 100), max(at, 0))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x OwnNote
			var t int64
			if err := rows.Scan(&x.Item, &x.Text, &t); err != nil {
				return err
			}
			x.At = time.Unix(t, 0).Format("2006-01-02 15:04")
			out = append(out, x)
		}
		return rows.Err()
	})
	return out, err
}

// SaveText keeps something an assistant wrote among the owner's files.
func (h *Hub) SaveText(ctx context.Context, who, title, text string) (string, int64, error) {
	title, err := between(title, "the title", 2, 120)
	if err != nil {
		return "", 0, err
	}
	if text = strings.TrimSpace(text); text == "" || len(text) > 1<<20 || !utf8.ValidString(text) {
		return "", 0, errors.New("the text is empty or longer than a megabyte")
	}
	id, had, err := h.Lib.AddText(ctx, title, text)
	if err != nil {
		return "", 0, err
	}
	if had {
		return id, 0, nil
	}
	c, err := h.change(ctx, who, "save_note", fmt.Sprintf("Saved %q in your files", title), nil, []Step{locked(`UPDATE docs SET gone = unixepoch() WHERE id = ?`, id)})
	return id, c, err
}

// NameWork sets right what the library calls a film, a series or an album.
func (h *Hub) NameWork(ctx context.Context, who, id, title, by, kind string, year int) (string, int64, error) {
	var w library.Work
	if err := h.DB.QueryRowContext(ctx, `SELECT kind, title, by, year FROM works WHERE id = ? AND gone = 0`, id).Scan(&w.Kind, &w.Title, &w.By, &w.Year); err != nil {
		return "", 0, errors.New("nothing in the library has that id")
	}
	if kind = cmp.Or(kind, w.Kind); !slices.Contains([]string{"film", "series", "album"}, kind) {
		return "", 0, errors.New("the kind is film, series or album")
	}
	title, err := between(cmp.Or(title, w.Title), "the title", 1, 160)
	if err != nil {
		return "", 0, err
	}
	if by, err = between(cmp.Or(by, w.By), "the maker", 0, 120); err != nil {
		return "", 0, err
	}
	if year = cmp.Or(year, w.Year); year != 0 && (year < 1880 || year > time.Now().Year()+1) {
		return "", 0, errors.New("that year can't be right")
	}
	say := fmt.Sprintf("Set %q right in the library", title)
	set := `UPDATE works SET kind = ?, title = ?, by = ?, year = ? WHERE id = ?`
	c, err := h.change(ctx, who, "change_work", say, []Step{step(set, kind, title, by, year, id)}, []Step{step(set, w.Kind, w.Title, w.By, w.Year, id)})
	return say, c, err
}

// Islands and the rest of the map's own questions are answered by the graph itself; this only gives them its items.
func (h *Hub) ThingItems(ctx context.Context, n graph.Node, most int) []View {
	return h.about(ctx, n.ID, most, "")
}

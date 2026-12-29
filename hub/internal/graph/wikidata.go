package graph

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
)

// The facts worth having on the map, and how each one reads.
var facts = map[string]string{
	"P57": "directed by", "P58": "written by", "P161": "with", "P162": "produced by", "P86": "music by", "P175": "performed by", "P50": "written by", "P170": "made by", "P178": "developed by",
	"P463": "member of", "P527": "includes", "P737": "influenced by", "P136": "a kind of", "P264": "released by", "P61": "discovered or invented by", "P112": "founded by", "P800": "known for",
	"P1066": "student of", "P144": "based on", "P4969": "led to", "P921": "about", "P674": "has the character", "P740": "formed in", "P1303": "plays", "P277": "written in", "P306": "runs on",
	"P1441": "appears in", "P179": "part of", "P361": "part of", "P279": "a kind of", "P1040": "cut by", "P344": "filmed by", "P2515": "costumes by",
}

// The works and people that name a thing say more about it than its own page does: a page about an
// actor names no films, but every film names its actors.
var back = map[string]string{
	"P161": "with", "P57": "directed by", "P58": "written by", "P175": "performed by", "P86": "music by", "P50": "written by", "P170": "made by", "P178": "developed by", "P61": "discovered or invented by",
	"P112": "founded by", "P737": "influenced by", "P463": "member of", "P144": "based on", "P1066": "student of", "P1441": "appears in", "P277": "written in", "P921": "about", "P1303": "plays",
}

const backMost = 14

type claim struct {
	Rank     string
	Mainsnak struct {
		Datavalue struct {
			Value json.RawMessage
		}
	}
}

type entity struct {
	ID           string
	Labels       map[string]struct{ Value string }
	Descriptions map[string]struct{ Value string }
	Claims       map[string][]claim
}

// ErrBusy is what's left when a site keeps saying that it's being asked too much.
var ErrBusy = errors.New("Wikidata is too busy right now")

var (
	api    = "https://www.wikidata.org/w/api.php"
	sparql = "https://query.wikidata.org/sparql"
	// rest is the least time between two requests, whoever makes them. Wikimedia counts all its sites together.
	rest = 500 * time.Millisecond
	// breath is the first wait when a site is busy and doesn't say for how long. It doubles each time.
	breath = 5 * time.Second
)

const (
	refusals = 8 // of the same request, before it's given up
	longest  = 2 * time.Minute
	patience = 45 * time.Second // of somebody who asked for one thing
)

// turn is when the next request may go out. Everyone who asks Wikidata waits for the same one.
var turn struct {
	sync.Mutex
	at time.Time
}

// queue waits for this request's turn.
func queue(ctx context.Context) error {
	turn.Lock()
	at := turn.at
	if now := time.Now(); at.Before(now) {
		at = now
	}
	turn.at = at.Add(rest)
	turn.Unlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Until(at)):
		return nil
	}
}

// hold keeps everyone back for a while, because the site asked for it.
func hold(d time.Duration) {
	turn.Lock()
	defer turn.Unlock()
	if at := time.Now().Add(d); at.After(turn.at) {
		turn.at = at
	}
}

// ask sends a request when it's its turn. When the site is busy it waits as long as the site says and asks again.
// busy may look at an answer that came with a 200 and still means no.
func ask(ctx context.Context, request func() (*http.Request, error), most int64, head map[string]string, busy func([]byte) bool) ([]byte, error) {
	for k := range refusals {
		if err := queue(ctx); err != nil {
			return nil, err
		}
		req, err := request()
		if err != nil {
			return nil, err
		}
		b, res, err := safehttp.Do(req, most, head)
		var code safehttp.StatusError
		if refused := errors.As(err, &code) && (code == http.StatusTooManyRequests || code == http.StatusServiceUnavailable); !refused && (err != nil || busy == nil || !busy(b)) {
			return b, err
		}
		wait := breath << k
		if n, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil && n >= 0 {
			// A little more, since theirs are rounded.
			wait = time.Duration(n)*time.Second + rest
		}
		hold(min(wait, longest))
	}
	return nil, ErrBusy
}

func wd(ctx context.Context, q url.Values, v any) error {
	q.Set("format", "json")
	// When Wikidata is busy or doesn't like a question it says so in an answer that looks like any other.
	type trouble struct{ Error struct{ Code, Info string } }
	said := func(b []byte) (t trouble) { _ = json.Unmarshal(b, &t); return t }
	b, err := ask(ctx, func() (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodGet, api+"?"+q.Encode(), nil)
	}, 48<<20, nil,
		func(b []byte) bool { c := said(b).Error.Code; return c == "ratelimited" || c == "maxlag" })
	if err != nil {
		return err
	}
	if no := said(b).Error; no.Code != "" {
		return fmt.Errorf("Wikidata says %s: %.120s", no.Code, no.Info)
	}
	return json.Unmarshal(b, v)
}

// rows asks the query service. The question goes in the body, because a long one doesn't fit in an address.
func rows(ctx context.Context, q string) ([]map[string]string, error) {
	b, err := ask(ctx, func() (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodPost, sparql, strings.NewReader(url.Values{"query": {q}}.Encode()))
	}, 16<<20, map[string]string{"Accept": "application/sparql-results+json", "Content-Type": "application/x-www-form-urlencoded"}, nil)
	if err != nil {
		return nil, err
	}
	var r struct {
		Results struct {
			Bindings []map[string]struct{ Value string }
		}
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	out := []map[string]string{}
	for _, x := range r.Results.Bindings {
		m := map[string]string{}
		for k, v := range x {
			m[k] = v.Value
		}
		out = append(out, m)
	}
	return out, nil
}

type found struct{ from, to, how, page string }

// namedBy finds, for each of these things, the best known works and people whose own page names it.
func namedBy(ctx context.Context, qs []string) (map[string][]found, error) {
	var props, each []string
	for p := range back {
		props = append(props, "wdt:"+p)
	}
	slices.Sort(props)
	for _, q := range qs {
		each = append(each, `{ SELECT ?i ?p ?s (wd:`+q+` AS ?q) WHERE { VALUES ?p { `+strings.Join(props, " ")+` } ?i ?p wd:`+q+` ; wikibase:sitelinks ?s . FILTER(?s > 3) } ORDER BY DESC(?s) LIMIT `+strconv.Itoa(backMost)+` }`)
	}
	l, err := rows(ctx, `SELECT ?i ?p ?q WHERE { `+strings.Join(each, " UNION ")+` }`)
	if err != nil {
		return nil, err
	}
	out := map[string][]found{}
	for _, x := range l {
		id, q := path.Base(x["i"]), path.Base(x["q"])
		if how := back[path.Base(x["p"])]; how != "" && isQ(id) {
			out[q] = append(out[q], found{from: id, to: q, how: how, page: id})
		}
	}
	return out, nil
}

// name is what the map shows of a thing that is only named by another one.
type name struct{ label, about, kind string }

const namesAtOnce = 150

// names finds what these things are called and what they are. The query service gives only that,
// where the pages themselves are hundreds of kilobytes each.
func names(ctx context.Context, ids []string) (map[string]name, error) {
	out := map[string]name{}
	for part := range slices.Chunk(ids, namesAtOnce) {
		l, err := rows(ctx, `SELECT ?i ?l ?d ?t WHERE { VALUES ?i { wd:`+strings.Join(part, " wd:")+` } ?i rdfs:label ?l . FILTER(lang(?l) = "en") OPTIONAL { ?i schema:description ?d . FILTER(lang(?d) = "en") } OPTIONAL { ?i wdt:P31 ?t } } ORDER BY ?i ?t`)
		if err != nil {
			return nil, err
		}
		for _, x := range l {
			id := path.Base(x["i"])
			n := name{x["l"], x["d"], cmp.Or(out[id].kind, kinds[path.Base(x["t"])])}
			out[id] = n
		}
	}
	return out, nil
}

func isQ(id string) bool {
	return len(id) > 1 && id[0] == 'Q' && strings.Trim(id[1:], "0123456789") == ""
}

func entities(ctx context.Context, ids []string, props string) (map[string]entity, error) {
	var r struct{ Entities map[string]entity }
	err := wd(ctx, url.Values{"action": {"wbgetentities"}, "ids": {strings.Join(ids, "|")}, "props": {props}, "languages": {"en"}}, &r)
	return r.Entities, err
}

// thing is one place on the map that Wikidata is asked about.
type thing struct{ id, label, kind string }

// together is how many things are looked up with the same few requests.
const together = 10

// Grow looks up things on the map that haven't been looked up yet and adds what Wikidata knows about them.
// Only things near the owner's topics are looked up, so the map grows outwards from there. What it got is
// kept after every few things, so the next time goes on from where this one stopped.
func (g *Graph) Grow(ctx context.Context, most int, log *slog.Logger) (added int, err error) {
	rows, err := g.DB.QueryContext(ctx, `SELECT n.id, n.label, n.kind FROM nodes n LEFT JOIN links l ON l.a = n.id OR l.b = n.id LEFT JOIN mentions m ON m.node = n.id
		WHERE n.looked = 0 AND n.topic <> '-' GROUP BY n.id ORDER BY (n.topic <> '') DESC, count(DISTINCT m.item) DESC, count(DISTINCT l.how || l.a || l.b) DESC LIMIT ?`, most)
	if err != nil {
		return 0, err
	}
	var list []thing
	for rows.Next() {
		var t thing
		if err := rows.Scan(&t.id, &t.label, &t.kind); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, t)
	}
	rows.Close()
	missed := 0
	for some := range slices.Chunk(list, together) {
		n, e := g.lookup(ctx, some)
		added += n
		if e != nil && ctx.Err() == nil && !errors.Is(e, ErrBusy) {
			// One of them may be what's wrong, and the others have done nothing.
			log.Info("map: asking one by one", "things", len(some), "err", e)
			for _, t := range some {
				n, one := g.lookup(ctx, []thing{t})
				added += n
				if one == nil {
					e = nil
				} else {
					log.Info("map: lookup failed", "thing", t.label, "err", one)
				}
				if errors.Is(one, ErrBusy) || ctx.Err() != nil {
					e = one
					break
				}
			}
		}
		if ctx.Err() != nil {
			return added, errors.Join(ctx.Err(), g.Reload(context.WithoutCancel(ctx)))
		}
		if e == nil {
			missed, err = 0, nil
			continue
		}
		// When nothing answers there's no use going on.
		if missed, err = missed+1, e; missed == 2 || errors.Is(e, ErrBusy) {
			break
		}
	}
	return added, errors.Join(err, g.Reload(ctx))
}

// Look asks Wikidata about one thing right away and says how many links that gave.
func (g *Graph) Look(ctx context.Context, id string) (int, error) {
	n, ok := g.Get(id)
	if !ok {
		return 0, fmt.Errorf("%q isn't on the map", id)
	}
	// Somebody is waiting for this one.
	soon, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	added, err := g.lookup(soon, []thing{{id, n.Label, n.Kind}})
	if err != nil {
		if soon.Err() != nil && ctx.Err() == nil {
			err = ErrBusy
		}
		return added, err
	}
	return added, g.Reload(ctx)
}

// lookup asks about a few things at once: one question for their own pages, one for the pages that
// name them, and one for what all of those are called.
func (g *Graph) lookup(ctx context.Context, some []thing) (int, error) {
	page := map[string]string{} // the thing's name here, and Wikidata's name for it
	var qs []string
	for _, t := range some {
		q := t.id
		if !isQ(q) {
			var err error
			if q, err = search(ctx, t.label, t.kind); err != nil {
				return 0, err
			}
			if q == "" {
				if _, err := g.DB.ExecContext(ctx, `UPDATE nodes SET looked = ? WHERE id = ?`, time.Now().Unix(), t.id); err != nil {
					return 0, err
				}
				continue
			}
		}
		page[t.id] = q
		if !slices.Contains(qs, q) {
			qs = append(qs, q)
		}
	}
	if len(qs) == 0 {
		return 0, nil
	}
	es, err := entities(ctx, qs, "claims|descriptions")
	if err != nil {
		return 0, err
	}
	list, err := namedBy(ctx, qs)
	if err != nil {
		return 0, err
	}
	var ids []string
	for _, q := range qs {
		for p, how := range facts {
			n := 0
			for _, c := range es[q].Claims[p] {
				var v struct{ ID string }
				if c.Rank == "deprecated" || json.Unmarshal(c.Mainsnak.Datavalue.Value, &v) != nil || !isQ(v.ID) || n == 10 {
					continue
				}
				n++
				list[q] = append(list[q], found{from: q, to: v.ID, how: how, page: q})
			}
		}
		for _, f := range list[q] {
			other := f.to
			if other == q {
				other = f.from
			}
			ids = append(ids, other)
		}
	}
	slices.Sort(ids)
	called, err := names(ctx, slices.Compact(ids))
	if err != nil {
		return 0, err
	}
	added := 0
	for _, t := range some {
		q, ok := page[t.id]
		if !ok {
			continue
		}
		n, err := g.tie(ctx, t.id, q, es[q].Descriptions["en"].Value, list[q], called)
		added += n
		if err != nil {
			return added, err
		}
	}
	return added, nil
}

// search finds Wikidata's name for something. Only an exact name counts, and never a page that lists
// several things of that name.
func search(ctx context.Context, label, kind string) (string, error) {
	var r struct {
		Search []struct{ ID, Label, Description string }
	}
	if err := wd(ctx, url.Values{"action": {"wbsearchentities"}, "search": {label}, "language": {"en"}, "type": {"item"}, "limit": {"5"}}, &r); err != nil {
		return "", err
	}
	for _, s := range r.Search {
		if strings.EqualFold(s.Label, label) && !strings.Contains(s.Description, "disambiguation") && fits(kind, s.Description) {
			return s.ID, nil
		}
	}
	return "", nil
}

// tie puts what was found about one thing on the map.
func (g *Graph) tie(ctx context.Context, id, q, about string, list []found, called map[string]name) (int, error) {
	tx, err := g.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	added := 0
	for _, f := range list {
		other := f.to
		if other == q {
			other = f.from
		}
		x := called[other]
		if x.label == "" || dull.MatchString(x.label) {
			continue
		}
		at := other
		// The same thing may be on the map already under a name of our own.
		_ = tx.QueryRowContext(ctx, `SELECT id FROM nodes WHERE label = ? COLLATE NOCASE LIMIT 1`, x.label).Scan(&at)
		if at == id {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO nodes (id, label, kind, about) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`, at, x.label, cmp.Or(x.kind, "Thing"), x.about); err != nil {
			return 0, err
		}
		from, to := id, at
		if f.to == q {
			from, to = at, id
		}
		// A show names its characters and each of them names the show. Once is enough.
		var said int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM links WHERE a = ? AND b = ?`, to, from).Scan(&said); err != nil {
			return 0, err
		}
		if said > 0 {
			continue
		}
		r, err := tx.ExecContext(ctx, `INSERT INTO links (a, b, how, source, found) VALUES (?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, from, to, f.how, "https://www.wikidata.org/wiki/"+f.page, now)
		if err != nil {
			return 0, err
		}
		n, _ := r.RowsAffected()
		added += int(n)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET looked = ?, about = CASE about WHEN '' THEN ? ELSE about END WHERE id = ?`, now, about, id); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return added, nil
}

// Facts finds a thing by its exact name and gives its text facts, such as the channel it publishes on.
func (g *Graph) Facts(ctx context.Context, label string) (id, about string, facts map[string][]string, err error) {
	var r struct {
		Search []struct{ ID, Label, Description string }
	}
	if err := wd(ctx, url.Values{"action": {"wbsearchentities"}, "search": {label}, "language": {"en"}, "type": {"item"}, "limit": {"5"}}, &r); err != nil {
		return "", "", nil, err
	}
	facts = map[string][]string{}
	most := -1
	for _, s := range r.Search {
		if !strings.EqualFold(s.Label, label) || strings.Contains(s.Description, "disambiguation") {
			continue
		}
		es, err := entities(ctx, []string{s.ID}, "claims")
		if err != nil {
			return "", "", nil, err
		}
		// Of several with the same name, the one the world wrote most about.
		c := es[s.ID].Claims
		if len(c) <= most {
			continue
		}
		most = len(c)
		id, about = s.ID, s.Description
		clear(facts)
		for p, l := range c {
			for _, x := range l {
				var v string
				if x.Rank != "deprecated" && json.Unmarshal(x.Mainsnak.Datavalue.Value, &v) == nil && v != "" && len(facts[p]) < 2 {
					facts[p] = append(facts[p], v)
				}
			}
		}
	}
	return id, about, facts, nil
}

// dull are pages about Wikipedia itself, and lists.
var dull = regexp.MustCompile(`(?i)^(?:list|category|template|portal|wikimedia|outline|timeline) (?:of|:)|filmography$|discography$|^wikimedia |, season \d+$|^season \d+$`)

// fits keeps a person from being matched with a film of the same name, and the other way round.
func fits(kind, about string) bool {
	about = strings.ToLower(about)
	person := false
	for _, w := range []string{"actor", "actress", "singer", "comedian", "engineer", "musician", "director", "physicist", "scientist", "inventor", "programmer", "composer", "rapper", "writer", "person", "born"} {
		person = person || strings.Contains(about, w)
	}
	switch strings.ToLower(kind) {
	case "person", "actor", "singer", "director", "inventor", "comedian":
		return person
	case "film", "show", "band", "song":
		return !person
	}
	return true
}

var kinds = map[string]string{"Q5": "Person", "Q11424": "Film", "Q5398426": "Show", "Q215380": "Band", "Q188451": "Genre", "Q201658": "Genre", "Q7725634": "Book", "Q515": "City", "Q9143": "Language", "Q7397": "Software", "Q34379": "Instrument", "Q95074": "Character", "Q15632617": "Character", "Q18127": "Label", "Q482994": "Album", "Q105543609": "Song", "Q7889": "Game", "Q24856": "Film series", "Q21191270": "Episode", "Q3464665": "Season", "Q341": "Free software", "Q9135": "Operating system", "Q4830453": "Company", "Q7058673": "Game series", "Q8274": "Manga", "Q571": "Book", "Q47461344": "Written work", "Q2031291": "Album", "Q134556": "Single", "Q7366": "Song"}

// Mention ties new items to the things on the map their titles and first lines name.
func (g *Graph) Mention(ctx context.Context) (int, error) {
	last := g.DB.Meta(ctx, "mentioned")
	if last == "" {
		last = "0"
	}
	rows, err := g.DB.QueryContext(ctx, `SELECT rowid, id, title || ' . ' || by || ' . ' || lede || ' . ' || substr(body, 1, 1500) FROM items WHERE rowid > ? ORDER BY rowid LIMIT 2000`, last)
	if err != nil {
		return 0, err
	}
	type hit struct{ item, node string }
	var hits []hit
	for rows.Next() {
		var id, text string
		if err := rows.Scan(&last, &id, &text); err != nil {
			rows.Close()
			return 0, err
		}
		for _, n := range g.Named(text) {
			hits = append(hits, hit{id, n.ID})
		}
	}
	rows.Close()
	tx, err := g.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	for _, h := range hits {
		if _, err := tx.ExecContext(ctx, `INSERT INTO mentions (item, node) SELECT ?, ? WHERE EXISTS (SELECT 1 FROM items WHERE id = ?) ON CONFLICT DO NOTHING`, h.item, h.node, h.item); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(hits), g.DB.SetMeta(ctx, "mentioned", fmt.Sprint(last))
}

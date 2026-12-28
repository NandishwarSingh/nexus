package graph

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
)

// The facts worth having on the map, and how each one reads.
var facts = map[string]string{
	"P57": "directed by", "P58": "written by", "P161": "with", "P162": "produced by", "P86": "music by", "P175": "performed by", "P50": "written by", "P170": "made by", "P178": "developed by",
	"P463": "member of", "P527": "includes", "P737": "influenced by", "P136": "a kind of", "P264": "released by", "P61": "discovered or invented by", "P112": "founded by", "P800": "known for",
	"P1066": "student of", "P144": "based on", "P4969": "led to", "P921": "about", "P674": "has the character", "P740": "formed in", "P1303": "plays", "P277": "written in", "P306": "runs on",
}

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

func wd(ctx context.Context, q url.Values, v any) error {
	q.Set("format", "json")
	q.Set("maxlag", "5")
	b, _, err := safehttp.Get(ctx, "https://www.wikidata.org/w/api.php?"+q.Encode(), 16<<20, nil)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func entities(ctx context.Context, ids []string, props string) (map[string]entity, error) {
	var r struct{ Entities map[string]entity }
	err := wd(ctx, url.Values{"action": {"wbgetentities"}, "ids": {strings.Join(ids, "|")}, "props": {props}, "languages": {"en"}}, &r)
	return r.Entities, err
}

// Grow looks up things on the map that haven't been looked up yet and adds what Wikidata knows about them.
// Only things near the owner's topics are looked up, so the map grows outwards from there.
func (g *Graph) Grow(ctx context.Context, most int, log *slog.Logger) (added int, err error) {
	rows, err := g.DB.QueryContext(ctx, `SELECT n.id, n.label, n.kind FROM nodes n LEFT JOIN links l ON l.a = n.id OR l.b = n.id LEFT JOIN mentions m ON m.node = n.id
		WHERE n.looked = 0 AND n.topic <> '-' GROUP BY n.id ORDER BY (n.topic <> '') DESC, count(DISTINCT m.item) DESC, count(DISTINCT l.how || l.a || l.b) DESC LIMIT ?`, most)
	if err != nil {
		return 0, err
	}
	type todo struct{ id, label, kind string }
	var list []todo
	for rows.Next() {
		var t todo
		if err := rows.Scan(&t.id, &t.label, &t.kind); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, t)
	}
	rows.Close()
	for _, t := range list {
		if ctx.Err() != nil {
			return added, ctx.Err()
		}
		n, err := g.lookup(ctx, t.id, t.label, t.kind)
		if err != nil {
			log.Info("map: lookup failed", "thing", t.label, "err", err)
			return added, err
		}
		added += n
		time.Sleep(1200 * time.Millisecond)
	}
	return added, g.Reload(ctx)
}

// Look asks Wikidata about one thing right away and says how many links that gave.
func (g *Graph) Look(ctx context.Context, id string) (int, error) {
	n, ok := g.Get(id)
	if !ok {
		return 0, fmt.Errorf("%q isn't on the map", id)
	}
	added, err := g.lookup(ctx, id, n.Label, n.Kind)
	if err != nil {
		return added, err
	}
	return added, g.Reload(ctx)
}

func (g *Graph) lookup(ctx context.Context, id, label, kind string) (int, error) {
	q := id
	if !(len(id) > 1 && id[0] == 'Q' && strings.Trim(id[1:], "0123456789") == "") {
		var r struct {
			Search []struct{ ID, Label, Description string }
		}
		if err := wd(ctx, url.Values{"action": {"wbsearchentities"}, "search": {label}, "language": {"en"}, "type": {"item"}, "limit": {"5"}}, &r); err != nil {
			return 0, err
		}
		q = ""
		for _, s := range r.Search {
			// Only an exact name counts, and never a page that lists several things of that name.
			if strings.EqualFold(s.Label, label) && !strings.Contains(s.Description, "disambiguation") && fits(kind, s.Description) {
				q = s.ID
				break
			}
		}
		if q == "" {
			_, err := g.DB.ExecContext(ctx, `UPDATE nodes SET looked = ? WHERE id = ?`, time.Now().Unix(), id)
			return 0, err
		}
	}
	es, err := entities(ctx, []string{q}, "claims|descriptions")
	if err != nil {
		return 0, err
	}
	e := es[q]
	type found struct{ to, how string }
	var list []found
	var ids []string
	for p, how := range facts {
		n := 0
		for _, c := range e.Claims[p] {
			var v struct{ ID string }
			if c.Rank == "deprecated" || json.Unmarshal(c.Mainsnak.Datavalue.Value, &v) != nil || v.ID == "" || n == 8 {
				continue
			}
			n++
			list = append(list, found{v.ID, how})
			ids = append(ids, v.ID)
		}
	}
	names := map[string]entity{}
	for k := 0; k < len(ids); k += 50 {
		m, err := entities(ctx, ids[k:min(k+50, len(ids))], "labels|descriptions|claims")
		if err != nil {
			return 0, err
		}
		for id, e := range m {
			names[id] = e
		}
	}
	tx, err := g.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	added := 0
	for _, f := range list {
		l := names[f.to].Labels["en"].Value
		if l == "" {
			continue
		}
		to := f.to
		// The same thing may be on the map already under a name of our own.
		_ = tx.QueryRowContext(ctx, `SELECT id FROM nodes WHERE label = ? COLLATE NOCASE LIMIT 1`, l).Scan(&to)
		if to == id {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO nodes (id, label, kind, about) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`, to, l, what(names[f.to]), names[f.to].Descriptions["en"].Value); err != nil {
			return added, err
		}
		r, err := tx.ExecContext(ctx, `INSERT INTO links (a, b, how, source, found) VALUES (?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`, id, to, f.how, "https://www.wikidata.org/wiki/"+q, now)
		if err != nil {
			return added, err
		}
		n, _ := r.RowsAffected()
		added += int(n)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET looked = ?, about = CASE about WHEN '' THEN ? ELSE about END WHERE id = ?`, now, e.Descriptions["en"].Value, id); err != nil {
		return added, err
	}
	return added, tx.Commit()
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

var kinds = map[string]string{"Q5": "Person", "Q11424": "Film", "Q5398426": "Show", "Q215380": "Band", "Q188451": "Genre", "Q201658": "Genre", "Q7725634": "Book", "Q515": "City", "Q9143": "Language", "Q7397": "Software", "Q34379": "Instrument", "Q95074": "Character", "Q15632617": "Character", "Q18127": "Label", "Q482994": "Album", "Q105543609": "Song", "Q7889": "Game"}

func what(e entity) string {
	for _, c := range e.Claims["P31"] {
		var v struct{ ID string }
		if json.Unmarshal(c.Mainsnak.Datavalue.Value, &v) == nil && kinds[v.ID] != "" {
			return kinds[v.ID]
		}
	}
	return "Thing"
}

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

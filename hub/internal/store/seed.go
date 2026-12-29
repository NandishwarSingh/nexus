package store

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// Seed is the owner's own file: what to follow and where the map starts. The hub reads it at every start,
// and what is no longer in it is no longer shown.
type Seed struct {
	// Never holds for every source: what the owner doesn't want to see anywhere.
	Never  string `json:"never"`
	Topics []struct {
		Topic
		Sources []struct {
			Kind          string `json:"kind"`
			URL           string `json:"url"`
			Title         string `json:"title"`
			Img           string `json:"img"`
			Every         int64  `json:"every"`
			AllowDownload bool   `json:"allow_download"`
			Must          string `json:"must"`
			Never         string `json:"never"`
			Because       string `json:"because"`
		} `json:"sources"`
	} `json:"topics"`
	Nodes []struct {
		ID, Label, Kind, About, Topic string
		// Wikidata is the page about this very thing, such as Q388, or "none" when there is none.
		// Without it the hub looks for one by name, and leaves the thing alone when it isn't sure.
		Wikidata string
	} `json:"nodes"`
	Links []struct {
		A, B, How, Source string
	} `json:"links"`
	Items []struct {
		Item
		Day string `json:"day"`
		// Whole says that Body is all there is to read, so the page itself isn't asked.
		Whole bool
	} `json:"items"`
}

// Every is how often each kind of source is asked, in seconds, when the file doesn't say.
var Every = map[string]int64{
	"feed": 3600, "youtube": 2 * 3600, "podcast": 6 * 3600, "releases": 24 * 3600, "bluesky": 3600, "mastodon": 2 * 3600, "lemmy": 2 * 3600,
	"hackernews": 3 * 3600, "telegram": 2 * 3600, "commons": 24 * 3600, "apod": 12 * 3600, "xkcd": 12 * 3600, "arxiv": 24 * 3600, "reddit": 8 * 3600, "radio": 7 * 24 * 3600, "github": 24 * 3600, "hncomments": 6 * 3600, "papers": 12 * 3600,
}

// LoadSeed puts the file's topics, sources, map and hand-picked items in. Loading it again changes only what the file changed.
func (d *DB) LoadSeed(ctx context.Context, path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var s Seed
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	for _, t := range s.Topics {
		for _, x := range t.Sources {
			for _, p := range []string{x.Must, never(s.Never, x.Never)} {
				if _, err := pattern(p); err != nil {
					return fmt.Errorf("%s: source %s: %w", path, x.Title, err)
				}
			}
		}
	}
	now := time.Now().Unix()
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Everything of the owner's starts as gone, and what the file still names comes back.
	if _, err := tx.ExecContext(ctx, `UPDATE sources SET off = 1 WHERE found_by = 'owner'`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE items SET kept = 0 WHERE kept = 1 AND source IS NULL AND mine = 0`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE topics SET weight = 0 WHERE id NOT LIKE 't-%'`); err != nil {
		return err
	}
	for k, t := range s.Topics {
		if t.ID == "" || t.Name == "" {
			return fmt.Errorf("%s: topic %d has no id or name", path, k+1)
		}
		if t.Private && t.Node != "" {
			return fmt.Errorf("%s: %s is private, and the map is open to visitors, so it can't have a place there", path, t.ID)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO topics (id, name, about, node, slot, because, img, since, place, weight, private) VALUES (?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT (id) DO UPDATE SET name = excluded.name, about = excluded.about, node = excluded.node, slot = excluded.slot, because = excluded.because, img = excluded.img, place = excluded.place, weight = excluded.weight, private = excluded.private`,
			t.ID, t.Name, t.About, t.Node, cmp.Or(t.Slot, "like"), t.Because, t.Img, now, k, cmp.Or(t.Weight, 1), t.Private); err != nil {
			return fmt.Errorf("topic %s: %w", t.ID, err)
		}
		for _, x := range t.Sources {
			every := cmp.Or(x.Every, Every[x.Kind])
			if every == 0 {
				return fmt.Errorf("topic %s: no such kind of source: %q", t.ID, x.Kind)
			}
			// A source that is asked more often from now on doesn't sit out the long wait it began with.
			if _, err := tx.ExecContext(ctx, `INSERT INTO sources (kind, url, title, topic, img, every, allow_download, must, never, since, because) VALUES (?,?,?,?,?,?,?,?,?,?,?)
				ON CONFLICT (url) DO UPDATE SET kind = excluded.kind, topic = excluded.topic, img = excluded.img, every = excluded.every, allow_download = excluded.allow_download, must = excluded.must, never = excluded.never, because = excluded.because, found_by = 'owner', off = paused, next_at = CASE WHEN fails = 0 AND last_ok > 0 THEN min(next_at, last_ok + excluded.every) ELSE next_at END, title = CASE excluded.title WHEN '' THEN title ELSE excluded.title END`,
				x.Kind, x.URL, x.Title, t.ID, x.Img, every, x.AllowDownload, x.Must, never(s.Never, x.Never), now, x.Because); err != nil {
				return fmt.Errorf("source %s: %w", x.URL, err)
			}
		}
	}
	// A source that moved takes along what it brought.
	if _, err := tx.ExecContext(ctx, `UPDATE items SET topic = (SELECT topic FROM sources WHERE id = items.source) WHERE kept = 0 AND source IN (SELECT id FROM sources WHERE off = 0) AND topic <> (SELECT topic FROM sources WHERE id = items.source)`); err != nil {
		return err
	}
	for _, n := range s.Nodes {
		if _, err := tx.ExecContext(ctx, `INSERT INTO nodes (id, label, kind, about, topic) VALUES (?,?,?,?,?) ON CONFLICT (id) DO UPDATE SET label = excluded.label, kind = excluded.kind, topic = excluded.topic`, n.ID, n.Label, n.Kind, n.About, n.Topic); err != nil {
			return fmt.Errorf("node %s: %w", n.ID, err)
		}
		if n.Wikidata == "" {
			continue
		}
		page := n.Wikidata
		if page == "none" {
			page = NoPage
		} else if !IsQ(page) {
			return fmt.Errorf("%s: %s: %q is not a Wikidata id, such as Q388, or none", path, n.ID, page)
		}
		if err := Pin(ctx, tx, n.ID, page); err != nil {
			return fmt.Errorf("node %s: %w", n.ID, err)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE nodes SET about = ? WHERE id = ? AND about = ''`, n.About, n.ID); err != nil {
			return fmt.Errorf("node %s: %w", n.ID, err)
		}
	}
	// A field that is no longer followed leaves the map too, with what was only there because of it.
	named, err := json.Marshal(s.Nodes)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE topic IN (SELECT id FROM topics WHERE weight = 0) AND id NOT IN (SELECT value ->> 'ID' FROM json_each(?))`, string(named)); err != nil {
		return err
	}
	for _, l := range s.Links {
		// Put another way in the file since last time.
		if _, err := tx.ExecContext(ctx, `DELETE FROM links WHERE a = ? AND b = ? AND source = ? AND how <> ?`, l.A, l.B, l.Source, l.How); err != nil {
			return err
		}
	}
	for _, l := range s.Links {
		if _, err := tx.ExecContext(ctx, `INSERT INTO links (a, b, how, source, found) VALUES (?,?,?,?,?) ON CONFLICT DO NOTHING`, l.A, l.B, l.How, l.Source, now); err != nil {
			return fmt.Errorf("link %s to %s: %w", l.A, l.B, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM nodes WHERE topic = '' AND NOT EXISTS (SELECT 1 FROM links WHERE a = nodes.id OR b = nodes.id) AND id NOT IN (SELECT value ->> 'ID' FROM json_each(?))`, string(named)); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, i := range s.Items {
		if t, err := time.Parse(time.DateOnly, i.Day); err == nil {
			i.Item.Date = t.Unix()
		}
		i.Kept = true
		if _, err := d.Put(ctx, i.Item); err != nil {
			return fmt.Errorf("item %s: %w", i.Title, err)
		}
		// It may be here already, brought in by a source under another name or topic. What was picked by hand wins.
		u := Canonical(i.URL)
		if _, err := d.ExecContext(ctx, `UPDATE items SET topic = ?, kind = ?, title = ?, by = ?, why = ?, path = ?, lede = CASE WHEN ? <> '' THEN ? ELSE lede END, date = CASE WHEN ? > 0 THEN ? ELSE date END WHERE url = ? AND (topic, kind, title, by, why, path) IS NOT (?, ?, ?, ?, ?, ?)`,
			i.Topic, i.Kind, i.Title, i.By, i.Why, i.Path, i.Lede, i.Lede, i.Date, i.Date, u, i.Topic, i.Kind, i.Title, i.By, i.Why, i.Path); err != nil {
			return fmt.Errorf("item %s: %w", i.Title, err)
		}
		if i.Whole {
			if _, err := d.ExecContext(ctx, `UPDATE items SET body = ?, lede = ?, read_state = 'read' WHERE url = ? AND body <> ?`, i.Body, i.Lede, u, i.Body); err != nil {
				return fmt.Errorf("item %s: %w", i.Title, err)
			}
		}
	}
	return d.Judge(ctx, 0)
}

func never(all, own string) string {
	if all == "" || own == "" {
		return cmp.Or(all, own)
	}
	return "(?:" + all + ")|(?:" + own + ")"
}

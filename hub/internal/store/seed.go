package store

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// Seed is the owner's own file: what to follow and where the map starts. The hub reads it at every start.
type Seed struct {
	Topics []struct {
		Topic
		Sources []struct {
			Kind          string `json:"kind"`
			URL           string `json:"url"`
			Title         string `json:"title"`
			Img           string `json:"img"`
			Every         int64  `json:"every"`
			AllowDownload bool   `json:"allow_download"`
		} `json:"sources"`
	} `json:"topics"`
	Nodes []struct {
		ID, Label, Kind, About, Topic string
	} `json:"nodes"`
	Links []struct {
		A, B, How, Source string
	} `json:"links"`
	Items []struct {
		Item
		Day string `json:"day"`
	} `json:"items"`
}

// Every is how often each kind of source is asked, in seconds, when the file doesn't say.
var Every = map[string]int64{
	"feed": 3600, "youtube": 2 * 3600, "podcast": 6 * 3600, "releases": 24 * 3600, "bluesky": 3600, "mastodon": 2 * 3600, "lemmy": 2 * 3600,
	"hackernews": 3 * 3600, "telegram": 2 * 3600, "commons": 24 * 3600, "apod": 12 * 3600, "xkcd": 12 * 3600, "arxiv": 24 * 3600, "reddit": 6 * 3600, "radio": 7 * 24 * 3600,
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
	now := time.Now().Unix()
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, t := range s.Topics {
		if t.ID == "" || t.Name == "" {
			return fmt.Errorf("%s: topic %d has no id or name", path, k+1)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO topics (id, name, about, node, slot, because, img, since, place) VALUES (?,?,?,?,?,?,?,?,?)
			ON CONFLICT (id) DO UPDATE SET name = excluded.name, about = excluded.about, node = excluded.node, slot = excluded.slot, because = excluded.because, img = excluded.img, place = excluded.place`,
			t.ID, t.Name, t.About, t.Node, cmp.Or(t.Slot, "like"), t.Because, t.Img, now, k); err != nil {
			return fmt.Errorf("topic %s: %w", t.ID, err)
		}
		for _, x := range t.Sources {
			every := cmp.Or(x.Every, Every[x.Kind])
			if every == 0 {
				return fmt.Errorf("topic %s: no such kind of source: %q", t.ID, x.Kind)
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO sources (kind, url, title, topic, img, every, allow_download) VALUES (?,?,?,?,?,?,?)
				ON CONFLICT (url) DO UPDATE SET kind = excluded.kind, topic = excluded.topic, img = excluded.img, every = excluded.every, allow_download = excluded.allow_download, title = CASE excluded.title WHEN '' THEN title ELSE excluded.title END`,
				x.Kind, x.URL, x.Title, t.ID, x.Img, every, x.AllowDownload); err != nil {
				return fmt.Errorf("source %s: %w", x.URL, err)
			}
		}
	}
	for _, n := range s.Nodes {
		if _, err := tx.ExecContext(ctx, `INSERT INTO nodes (id, label, kind, about, topic) VALUES (?,?,?,?,?) ON CONFLICT (id) DO UPDATE SET label = excluded.label, kind = excluded.kind, topic = excluded.topic`, n.ID, n.Label, n.Kind, n.About, n.Topic); err != nil {
			return fmt.Errorf("node %s: %w", n.ID, err)
		}
	}
	for _, l := range s.Links {
		if _, err := tx.ExecContext(ctx, `INSERT INTO links (a, b, how, source, found) VALUES (?,?,?,?,?) ON CONFLICT DO NOTHING`, l.A, l.B, l.How, l.Source, now); err != nil {
			return fmt.Errorf("link %s to %s: %w", l.A, l.B, err)
		}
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
	}
	return nil
}

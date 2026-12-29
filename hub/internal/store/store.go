// Package store holds everything public: sources, items, the map and the library's film and song files.
package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/base32"
	"fmt"
	"io/fs"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
)

//go:embed migrations/*.sql
var migrations embed.FS

type DB struct {
	*sql.DB
	// Asks is set while a reader is there to give its opinion. New things wait for it.
	Asks atomic.Bool
	// open is what a visitor may read: nothing the owner added, no private topic, nothing the door turned away.
	open bool
}

// Visitor gives the same database as a visitor sees it.
func (d *DB) Visitor() *DB { return &DB{DB: d.DB, open: true} }

// Open opens the public database and brings its tables up to date.
func Open(ctx context.Context, path string) (*DB, error) {
	db, err := sql.Open("sqlite3", "file:"+path+"?_pragma=journal_mode(wal)&_pragma=busy_timeout(8000)&_pragma=foreign_keys(1)&_pragma=synchronous(normal)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(6)
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return nil, err
	}
	if err := Migrate(ctx, db, sub); err != nil {
		db.Close()
		return nil, err
	}
	d := &DB{DB: db}
	d.Asks.Store(d.Meta(ctx, "reader") == "yes")
	return d, nil
}

// SetAsks says whether a reader is there. It is remembered, so nothing slips in unread while the hub starts.
func (d *DB) SetAsks(ctx context.Context, there bool) error {
	if d.Asks.Swap(there) == there {
		return nil
	}
	v := "no"
	if there {
		v = "yes"
	}
	return d.SetMeta(ctx, "reader", v)
}

// Migrate runs the timestamped files in dir that haven't run yet.
func Migrate(ctx context.Context, db *sql.DB, dir fs.FS) error {
	p, err := goose.NewProvider(database.DialectSQLite3, db, dir)
	if err != nil {
		return err
	}
	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}

type Topic struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	About   string `json:"about"`
	Node    string `json:"node"`
	Slot    string `json:"slot"`
	Because string `json:"because"`
	Img     string `json:"img"`
	Since   int64  `json:"since"`
	Place   int    `json:"place"`
	// Weight is how much of it the owner asked for. Nothing of a topic with 0 is shown.
	Weight float64 `json:"weight"`
	// Private keeps the topic, and everything in it, from visitors.
	Private bool `json:"private,omitempty"`
}

type Source struct {
	ID            int64
	Kind          string
	URL           string
	Title         string
	Topic         string
	Img           string
	Every         int64
	NextAt        int64
	LastOK        int64
	Fails         int
	Error         string
	ETag          string
	Modified      string
	AllowDownload bool
	FoundBy       string
	TrialUntil    int64
	Off           bool
	Paused        bool
	Since         int64
	// Because is what the owner likes that led to this source.
	Because string
	// Must and Never are patterns every title from here is held against, see Fits.
	Must, Never string
}

// chosen is how the address of a list looks that holds the shorts of a channel people watched most.
const chosen = "playlist_id=UUPS"

// Chosen says that a source only brings what a channel's own viewers watched most. Millions have
// judged those already, so nobody has to read their titles first.
func (s Source) Chosen() bool { return strings.Contains(s.URL, chosen) }

// Adopt moves something that came another way before to a source that vouches for it. Whatever was
// said about it when nobody knew how many people like it doesn't count any more.
func (d *DB) Adopt(ctx context.Context, s Source, url string) error {
	_, err := d.ExecContext(ctx, `UPDATE items SET source = ?, topic = ?, opinion = '' WHERE url = ? AND source <> ? AND kept = 0 AND mine = 0 AND let = 0`, s.ID, s.Topic, Canonical(url), s.ID)
	return err
}

type Comment struct {
	Who  string `json:"who"`
	Text string `json:"text"`
	Up   int    `json:"up,omitempty"`
}

type Item struct {
	ID        string
	Source    sql.NullInt64
	Topic     string
	Kind      string
	Title     string
	By        string
	Site      string
	URL       string
	Date      int64
	Added     int64
	Lede      string
	Body      string
	Img       string
	W, H      int
	ImgState  string
	YT        string
	Src       string
	Len       int
	Views     int64
	Likes     int64
	Net       string
	Who       string
	At        string
	Av        string
	Credit    string
	Words     string
	Kept      bool
	Comments  []Comment
	Said      int // how many comments are stored
	ReadState string
	// Copy is the name of the hub's own copy of Src, when it has one.
	Copy string
	// Why says in a sentence why it's here, and Path is the way to it on the map, as node ids with commas.
	Why, Path string
}

var tracking = map[string]bool{"fbclid": true, "gclid": true, "igshid": true, "ref": true, "ref_src": true, "at_medium": true, "at_campaign": true, "cmpid": true, "smid": true, "si": true}

// Canonical makes two addresses of the same page equal: no fragment, no tracking, no "www.".
func Canonical(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return strings.TrimSpace(raw)
	}
	u.Scheme, u.Fragment, u.User = "https", "", nil
	u.Host = strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	q := u.Query()
	for k := range q {
		if tracking[strings.ToLower(k)] || strings.HasPrefix(strings.ToLower(k), "utm_") {
			q.Del(k)
		}
	}
	u.RawQuery = q.Encode()
	if u.Path != "/" {
		u.Path = strings.TrimSuffix(u.Path, "/")
	}
	if u.Host == "youtu.be" {
		return "https://youtube.com/watch?v=" + strings.TrimPrefix(u.Path, "/")
	}
	if u.Host == "m.youtube.com" || u.Host == "music.youtube.com" {
		u.Host = "youtube.com"
	}
	return u.String()
}

// ID is a short name for an address that stays the same.
func ID(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(h[:8]))
}

const itemCols = `items.id, items.source, items.topic, items.kind, items.title, items.by, items.site, items.url, items.date, items.added, items.lede, items.body, items.img, items.w, items.h, items.img_state, items.yt, items.src, items.len, items.views, items.likes, items.net, items.who, items.at, items.av, items.credit, items.words, items.kept, items.read_state, items.why, items.path, items.copy, (SELECT count(*) FROM comments WHERE item = items.id)`

func scanItem(r interface{ Scan(...any) error }) (Item, error) {
	var i Item
	err := r.Scan(&i.ID, &i.Source, &i.Topic, &i.Kind, &i.Title, &i.By, &i.Site, &i.URL, &i.Date, &i.Added, &i.Lede, &i.Body, &i.Img, &i.W, &i.H, &i.ImgState, &i.YT, &i.Src, &i.Len, &i.Views, &i.Likes, &i.Net, &i.Who, &i.At, &i.Av, &i.Credit, &i.Words, &i.Kept, &i.ReadState, &i.Why, &i.Path, &i.Copy, &i.Said)
	return i, err
}

// Put stores an item, or refreshes its numbers if it's here already. It says whether it was new.
func (d *DB) Put(ctx context.Context, i Item) (bool, error) {
	i.URL = Canonical(i.URL)
	if i.ID == "" {
		i.ID = ID(i.URL)
	}
	now := time.Now().Unix()
	if i.Date == 0 || i.Date > now+3600 {
		i.Date = now
	}
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	// What a source brings waits at the door until it was judged.
	fit := in
	if i.Source.Valid && !i.Kept {
		fit = wait
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO items (id, source, topic, kind, title, by, site, url, date, added, lede, body, img, w, h, yt, src, len, views, likes, net, who, at, av, credit, words, kept, why, path, fit)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`,
		i.ID, i.Source, i.Topic, i.Kind, i.Title, i.By, i.Site, i.URL, i.Date, now, i.Lede, i.Body, i.Img, i.W, i.H, i.YT, i.Src, i.Len, i.Views, i.Likes, i.Net, i.Who, i.At, i.Av, i.Credit, i.Words, i.Kept, i.Why, i.Path, fit)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE items SET views = max(views, ?), likes = max(likes, ?), kept = max(kept, ?) WHERE url = ?`, i.Views, i.Likes, i.Kept, i.URL); err != nil {
			return false, err
		}
		return false, tx.Commit()
	}
	for k, c := range i.Comments {
		if _, err := tx.ExecContext(ctx, `INSERT INTO comments (item, place, who, text, up) VALUES (?,?,?,?,?)`, i.ID, k, c.Who, c.Text, c.Up); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}

// forAll is what an item has to be before a visitor may see it.
const forAll = `mine = 0 AND topic NOT IN (SELECT id FROM topics WHERE private = 1)`

func (d *DB) Item(ctx context.Context, id string) (Item, error) {
	return scanItem(d.QueryRowContext(ctx, `SELECT `+itemCols+` FROM items WHERE id = ? AND (? = 0 OR fit = 1 AND `+forAll+`)`, id, d.open))
}

// Items runs a query that picks items; where starts after "FROM items". What the door turned away is never among them.
func (d *DB) Items(ctx context.Context, where string, args ...any) ([]Item, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+itemCols+` FROM (SELECT rowid, * FROM items WHERE fit = 1 AND (? = 0 OR `+forAll+`)) AS items `+where, append([]any{d.open}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		i, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (d *DB) Comments(ctx context.Context, id string) ([]Comment, error) {
	rows, err := d.QueryContext(ctx, `SELECT who, text, up FROM comments WHERE item = ? ORDER BY place`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Comment{}
	for rows.Next() {
		var c Comment
		if err := rows.Scan(&c.Who, &c.Text, &c.Up); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (d *DB) Topics(ctx context.Context) ([]Topic, error) {
	rows, err := d.QueryContext(ctx, `SELECT id, name, about, node, slot, because, img, since, place, weight, private FROM topics WHERE ? = 0 OR private = 0 ORDER BY place, name`, d.open)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Topic
	for rows.Next() {
		var t Topic
		if err := rows.Scan(&t.ID, &t.Name, &t.About, &t.Node, &t.Slot, &t.Because, &t.Img, &t.Since, &t.Place, &t.Weight, &t.Private); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

const sourceCols = `id, kind, url, title, topic, img, every, next_at, last_ok, fails, error, etag, modified, allow_download, found_by, trial_until, off, paused, must, never, since, because`

func (d *DB) Sources(ctx context.Context, where string, args ...any) ([]Source, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+sourceCols+` FROM sources `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Source
	for rows.Next() {
		var s Source
		if err := rows.Scan(&s.ID, &s.Kind, &s.URL, &s.Title, &s.Topic, &s.Img, &s.Every, &s.NextAt, &s.LastOK, &s.Fails, &s.Error, &s.ETag, &s.Modified, &s.AllowDownload, &s.FoundBy, &s.TrialUntil, &s.Off, &s.Paused, &s.Must, &s.Never, &s.Since, &s.Because); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// Match turns what a person typed into a full-text query: every word, the last one as a prefix.
func Match(q string, any bool) string {
	var w []string
	for _, x := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool { return !isWord(r) }) {
		w = append(w, `"`+x+`"`)
	}
	if len(w) == 0 {
		return ""
	}
	w[len(w)-1] += "*"
	if any {
		return strings.Join(w, " OR ")
	}
	return strings.Join(w, " ")
}

func (d *DB) Meta(ctx context.Context, k string) string {
	var v string
	_ = d.QueryRowContext(ctx, `SELECT v FROM meta WHERE k = ?`, k).Scan(&v)
	return v
}

func (d *DB) SetMeta(ctx context.Context, k, v string) error {
	_, err := d.ExecContext(ctx, `INSERT INTO meta (k, v) VALUES (?, ?) ON CONFLICT (k) DO UPDATE SET v = excluded.v`, k, v)
	return err
}

// Note writes a line in the hub's own log, the one the status page shows.
func (d *DB) Note(ctx context.Context, what, text string) {
	_, _ = d.ExecContext(ctx, `INSERT INTO events (at, what, text) VALUES (?, ?, ?)`, time.Now().Unix(), what, text)
}

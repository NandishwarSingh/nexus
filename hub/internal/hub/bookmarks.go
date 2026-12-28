package hub

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	xhtml "golang.org/x/net/html"

	"github.com/NandishwarSingh/nexus/hub/internal/store"
	"github.com/NandishwarSingh/nexus/hub/internal/vault"
)

type Bookmark struct {
	ID     string `json:"id"`
	URL    string `json:"url"`
	Title  string `json:"title"`
	Site   string `json:"site"`
	Folder string `json:"folder"`
	Note   string `json:"note"`
	Img    string `json:"img"`
	At     string `json:"at"`
	State  string `json:"state"`
	Words  int    `json:"words"`
	Snip   string `json:"snip,omitempty"`
}

const bookmarkCols = `id, url, title, site, folder, note, img, at, state, text`

func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := n
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i]
}

func cleanBookmarkURL(raw string) (u, canonical, site string, err error) {
	u = strings.TrimSpace(raw)
	if len(u) > 4000 {
		return "", "", "", bad("that address is too long")
	}
	p, perr := url.Parse(u)
	if perr != nil || p.Host == "" || (strings.ToLower(p.Scheme) != "http" && strings.ToLower(p.Scheme) != "https") {
		return "", "", "", bad("that isn't a link")
	}
	canonical = store.Canonical(u)
	c, perr := url.Parse(canonical)
	if perr != nil || c.Host == "" {
		return "", "", "", bad("that isn't a link")
	}
	return u, canonical, strings.ToLower(c.Hostname()), nil
}

func cleanFields(title, folder, note, site string) (string, string, string, error) {
	title = strings.TrimSpace(title)
	folder = strings.TrimSpace(folder)
	note = strings.TrimSpace(note)
	if len([]rune(title)) > 300 {
		return "", "", "", bad("that title is too long")
	}
	if len([]rune(folder)) > 80 {
		return "", "", "", bad("that folder name is too long")
	}
	if len([]rune(note)) > 4000 {
		return "", "", "", bad("that note is too long")
	}
	if title == "" {
		title = clipRunes(site, 300)
	}
	return title, folder, note, nil
}

func scanBookmark(r interface{ Scan(...any) error }, snip *string) (Bookmark, string, error) {
	var b Bookmark
	var at int64
	var text string
	dst := []any{&b.ID, &b.URL, &b.Title, &b.Site, &b.Folder, &b.Note, &b.Img, &at, &b.State, &text}
	if snip != nil {
		dst = append(dst, snip)
	}
	if err := r.Scan(dst...); err != nil {
		return Bookmark{}, "", err
	}
	b.At = time.Unix(at, 0).UTC().Format(time.RFC3339)
	b.Words = len(strings.Fields(text))
	return b, text, nil
}

// SaveBookmark keeps a page the owner saved, or updates the one already here.
func (h *Hub) SaveBookmark(ctx context.Context, raw, title, folder, note string) (Bookmark, bool, error) {
	var out Bookmark
	fresh := false
	er := h.Vault.With(func(db *sql.DB) error {
		u, canonical, site, err := cleanBookmarkURL(raw)
		if err != nil {
			return err
		}
		title, folder, note, err := cleanFields(title, folder, note, site)
		if err != nil {
			return err
		}
		id := store.ID(canonical)
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		var one int
		switch err := tx.QueryRowContext(ctx, `SELECT 1 FROM bookmarks WHERE id = ?`, id).Scan(&one); {
		case err == sql.ErrNoRows:
			fresh = true
		case err != nil:
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO bookmarks (id, url, title, site, folder, note, at, gone, state, tries)
			VALUES (?, ?, ?, ?, ?, ?, ?, 0, 'new', 0)
			ON CONFLICT(id) DO UPDATE SET
				gone = 0,
				title = CASE WHEN bookmarks.title = '' OR bookmarks.title = bookmarks.site THEN excluded.title ELSE bookmarks.title END,
				folder = CASE WHEN bookmarks.folder = '' THEN excluded.folder ELSE bookmarks.folder END,
				note = CASE WHEN bookmarks.note = '' THEN excluded.note ELSE bookmarks.note END`,
			id, u, title, site, folder, note, time.Now().Unix()); err != nil {
			return err
		}
		var at int64
		var text string
		if err := tx.QueryRowContext(ctx, `SELECT `+bookmarkCols+` FROM bookmarks WHERE id = ?`, id).Scan(
			&out.ID, &out.URL, &out.Title, &out.Site, &out.Folder, &out.Note, &out.Img, &at, &out.State, &text); err != nil {
			return err
		}
		out.At = time.Unix(at, 0).UTC().Format(time.RFC3339)
		out.Words = len(strings.Fields(text))
		return tx.Commit()
	})
	if er != nil {
		return Bookmark{}, false, er
	}
	return out, fresh, nil
}

// Bookmarks lists saved pages, newest first or by the best match for q.
func (h *Hub) Bookmarks(ctx context.Context, q, folder string, at, n int, gone bool) (list []Bookmark, folders map[string]int, total int, err error) {
	list = []Bookmark{}
	folders = map[string]int{}
	n = min(max(n, 1), 100)
	at = max(at, 0)
	q = strings.TrimSpace(q)
	err = h.Vault.With(func(db *sql.DB) error {
		goneWhere := `gone = 0`
		if gone {
			goneWhere = `gone > 0`
		}
		rows, err := db.QueryContext(ctx, `SELECT folder, count(*) FROM bookmarks WHERE gone = 0 GROUP BY folder`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var f string
			var c int
			if err := rows.Scan(&f, &c); err != nil {
				rows.Close()
				return err
			}
			folders[f] = c
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if q == "" {
			where := `WHERE ` + goneWhere + ` AND (? = '' OR folder = ?)`
			if err := db.QueryRowContext(ctx, `SELECT count(*) FROM bookmarks `+where, folder, folder).Scan(&total); err != nil {
				return err
			}
			rows, err := db.QueryContext(ctx, `SELECT `+bookmarkCols+` FROM bookmarks `+where+` ORDER BY at DESC, rowid DESC LIMIT ? OFFSET ?`, folder, folder, n, at)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				b, _, err := scanBookmark(rows, nil)
				if err != nil {
					return err
				}
				list = append(list, b)
			}
			return rows.Err()
		}
		m := store.Match(q, false)
		count := func(match string) (int, error) {
			var c int
			err := db.QueryRowContext(ctx, `SELECT count(*) FROM bookmarks_fts f JOIN bookmarks b ON b.rowid = f.rowid
				WHERE bookmarks_fts MATCH ? AND b.`+goneWhere+` AND (? = '' OR b.folder = ?)`, match, folder, folder).Scan(&c)
			return c, err
		}
		if m != "" {
			total, err = count(m)
			if err != nil {
				return err
			}
			if total == 0 {
				m = store.Match(q, true)
				total, err = count(m)
				if err != nil {
					return err
				}
			}
		}
		if m == "" || total == 0 {
			return nil
		}
		var snip string
		rows, err = db.QueryContext(ctx, `SELECT b.id, b.url, b.title, b.site, b.folder, b.note, b.img, b.at, b.state, b.text,
			snippet(bookmarks_fts, -1, '', '', '...', 24)
			FROM bookmarks_fts f JOIN bookmarks b ON b.rowid = f.rowid
			WHERE bookmarks_fts MATCH ? AND b.`+goneWhere+` AND (? = '' OR b.folder = ?)
			ORDER BY bm25(bookmarks_fts, 8, 2, 4, 4, 1) LIMIT ? OFFSET ?`, m, folder, folder, n, at)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			b, _, err := scanBookmark(rows, &snip)
			if err != nil {
				return err
			}
			b.Snip = snip
			list = append(list, b)
		}
		return rows.Err()
	})
	if err != nil {
		return []Bookmark{}, map[string]int{}, 0, err
	}
	return list, folders, total, nil
}

// ReadBookmark gives one saved page together with its text.
func (h *Hub) ReadBookmark(ctx context.Context, id string) (Bookmark, string, error) {
	var b Bookmark
	var text string
	err := h.Vault.With(func(db *sql.DB) error {
		var err error
		b, text, err = scanBookmark(db.QueryRowContext(ctx, `SELECT `+bookmarkCols+` FROM bookmarks WHERE id = ?`, id), nil)
		return err
	})
	return b, text, err
}

// EditBookmark changes only the fields the caller set.
func (h *Hub) EditBookmark(ctx context.Context, id string, title, folder, note *string) error {
	return h.Vault.With(func(db *sql.DB) error {
		sets, args := []string{}, []any{}
		add := func(col, v string, most int) error {
			if len([]rune(v)) > most {
				return bad("that " + col + " is too long")
			}
			sets, args = append(sets, col+` = ?`), append(args, v)
			return nil
		}
		if title != nil {
			if err := add("title", strings.TrimSpace(*title), 300); err != nil {
				return err
			}
		}
		if folder != nil {
			if err := add("folder", strings.TrimSpace(*folder), 80); err != nil {
				return err
			}
		}
		if note != nil {
			if err := add("note", strings.TrimSpace(*note), 4000); err != nil {
				return err
			}
		}
		if len(sets) == 0 {
			var one int
			return db.QueryRowContext(ctx, `SELECT 1 FROM bookmarks WHERE id = ?`, id).Scan(&one)
		}
		args = append(args, id)
		res, err := db.ExecContext(ctx, `UPDATE bookmarks SET `+strings.Join(sets, `, `)+` WHERE id = ?`, args...)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			var one int
			return db.QueryRowContext(ctx, `SELECT 1 FROM bookmarks WHERE id = ?`, id).Scan(&one)
		}
		return nil
	})
}

// RemoveBookmark puts a bookmark in the bin or brings it back.
func (h *Hub) RemoveBookmark(ctx context.Context, id string, gone bool) error {
	return h.Vault.With(func(db *sql.DB) error {
		var res sql.Result
		var err error
		if gone {
			res, err = db.ExecContext(ctx, `UPDATE bookmarks SET gone = ? WHERE id = ?`, time.Now().Unix(), id)
		} else {
			res, err = db.ExecContext(ctx, `UPDATE bookmarks SET gone = 0 WHERE id = ?`, id)
		}
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			var one int
			return db.QueryRowContext(ctx, `SELECT 1 FROM bookmarks WHERE id = ?`, id).Scan(&one)
		}
		return nil
	})
}

type fetchJob struct {
	id       string
	url      string
	title    string
	site     string
	state    string
	tries    int
	text     string
	img      string
	update   bool
	skipPage bool
}

func privateHost(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return true
	}
	h := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if h == "" {
		return true
	}
	if net.ParseIP(h) != nil {
		return true
	}
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".ts.net") {
		return true
	}
	return !strings.Contains(h, ".")
}

// FetchBookmarks reads the pages of bookmarks that haven't been read yet or failed before.
func (h *Hub) FetchBookmarks(ctx context.Context, most int) (int, error) {
	// Saving a page asks for this too, and a page is read by one of them.
	h.reading.Lock()
	defer h.reading.Unlock()
	if most < 0 {
		most = 0
	}
	jobs := []fetchJob{}
	err := h.Vault.With(func(db *sql.DB) error {
		rows, err := db.QueryContext(ctx, `SELECT id, url, title, site, tries, text, img FROM bookmarks
			WHERE gone = 0 AND state IN ('new','failed') AND tries < 3 ORDER BY at, tries LIMIT ?`, most)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var j fetchJob
			if err := rows.Scan(&j.id, &j.url, &j.title, &j.site, &j.tries, &j.text, &j.img); err != nil {
				return err
			}
			jobs = append(jobs, j)
		}
		return rows.Err()
	})
	if err != nil {
		return 0, err
	}
	for k := range jobs {
		j := &jobs[k]
		if privateHost(j.url) {
			j.update, j.skipPage = true, true
			j.state = "read"
			j.text = ""
			continue
		}
		if h.Fetch == nil {
			return 0, fmt.Errorf("no fetcher")
		}
		title, _, text, img, ferr := h.Fetch.Page(ctx, j.url)
		j.update = true
		j.tries++
		if ferr != nil {
			j.state = "failed"
			continue
		}
		j.state = "read"
		j.text = cutBytes(text, 200_000)
		j.img = img
		if title = strings.TrimSpace(title); title != "" && (j.title == "" || j.title == j.site) {
			j.title = clipRunes(title, 300)
		}
	}
	done := 0
	for _, j := range jobs {
		if j.update && !j.skipPage {
			done++
		}
	}
	err = h.Vault.With(func(db *sql.DB) error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		for _, j := range jobs {
			if !j.update {
				continue
			}
			if _, err := tx.ExecContext(ctx, `UPDATE bookmarks SET title = CASE WHEN title = '' OR title = site THEN ? ELSE title END, text = ?, img = ?, state = ?, tries = ? WHERE id = ?`,
				j.title, j.text, j.img, j.state, j.tries, j.id); err != nil {
				return err
			}
		}
		return tx.Commit()
	})
	return done, err
}

/* ----------------------------------------------------------------- imports -- */

func bookmarkAllowed(raw string) bool {
	u := strings.TrimSpace(raw)
	if u == "" || len(u) > 4000 {
		return false
	}
	p, err := url.Parse(u)
	if err != nil || p.Host == "" {
		return false
	}
	switch strings.ToLower(p.Scheme) {
	case "http", "https":
		return true
	default:
		return false
	}
}

func bookmarkFromParts(raw, title, folder, at string) Bookmark {
	u := strings.TrimSpace(raw)
	canonical := store.Canonical(u)
	site := ""
	if p, err := url.Parse(canonical); err == nil {
		site = strings.ToLower(p.Hostname())
	}
	return Bookmark{ID: store.ID(canonical), URL: u, Title: strings.TrimSpace(title), Site: site, Folder: folder, At: at, State: "new"}
}

var topFolders = map[string]bool{"bookmarks bar": true, "other bookmarks": true, "mobile bookmarks": true, "bookmarks": true}

func isTopFolder(name string) bool {
	return topFolders[strings.ToLower(strings.TrimSpace(name))]
}

// ParseBookmarks reads a browser's exported bookmarks, in HTML or Chrome's JSON.
func ParseBookmarks(b []byte) ([]Bookmark, error) {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	trim := bytes.TrimSpace(b)
	if len(trim) == 0 {
		return nil, bad("there are no bookmarks in that file")
	}
	if trim[0] == '{' {
		return parseChromeBookmarks(trim)
	}
	if trim[0] == '<' {
		return parseHTMLBookmarks(trim)
	}
	return nil, bad("that isn't a bookmarks file")
}

func joinFolders(stack []string) string {
	var out []string
	for _, s := range stack {
		if s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, " / ")
}

func parseHTMLBookmarks(b []byte) ([]Bookmark, error) {
	z := xhtml.NewTokenizer(bytes.NewReader(b))
	out := []Bookmark{}
	var stack []string
	var pendingFolder string
	var hasPending bool
	var inH3, inA bool
	var h3, aTitle strings.Builder
	var href, addDate string

	finishA := func() error {
		if !inA {
			return nil
		}
		inA = false
		raw := strings.TrimSpace(href)
		title := strings.TrimSpace(aTitle.String())
		date := addDate
		href, addDate = "", ""
		aTitle.Reset()
		if !bookmarkAllowed(raw) {
			return nil
		}
		if len(out) >= 20000 {
			return bad("that file has more than 20,000 bookmarks")
		}
		at := ""
		if sec, err := strconv.ParseInt(strings.TrimSpace(date), 10, 64); err == nil && sec > 0 {
			at = time.Unix(sec, 0).UTC().Format(time.RFC3339)
		}
		out = append(out, bookmarkFromParts(raw, title, joinFolders(stack), at))
		return nil
	}

	for {
		tt := z.Next()
		if tt == xhtml.ErrorToken {
			if err := finishA(); err != nil {
				return nil, err
			}
			if z.Err() == io.EOF {
				break
			}
			return nil, z.Err()
		}
		tok := z.Token()
		switch tt {
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			name := strings.ToLower(tok.Data)
			switch name {
			case "dl":
				if err := finishA(); err != nil {
					return nil, err
				}
				folder := ""
				if hasPending {
					folder = pendingFolder
					hasPending = false
				}
				if folder != "" && isTopFolder(folder) && joinFolders(stack) == "" {
					folder = ""
				}
				depth := 0
				for _, s := range stack {
					if s != "" {
						depth++
					}
				}
				if folder != "" {
					depth++
				}
				if depth > 50 {
					return nil, bad("the folders are nested more than 50 deep")
				}
				stack = append(stack, folder)
			case "h3":
				inH3 = true
				h3.Reset()
			case "a":
				if err := finishA(); err != nil {
					return nil, err
				}
				inA = true
				href, addDate = "", ""
				aTitle.Reset()
				for _, a := range tok.Attr {
					switch strings.ToLower(a.Key) {
					case "href":
						href = a.Val
					case "add_date":
						addDate = a.Val
					}
				}
			case "dt":
				if err := finishA(); err != nil {
					return nil, err
				}
			}
		case xhtml.EndTagToken:
			name := strings.ToLower(tok.Data)
			switch name {
			case "h3":
				if inH3 {
					pendingFolder, hasPending = strings.TrimSpace(h3.String()), true
					inH3 = false
					h3.Reset()
				}
			case "a":
				if err := finishA(); err != nil {
					return nil, err
				}
			case "dl":
				if err := finishA(); err != nil {
					return nil, err
				}
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
				hasPending = false
			}
		case xhtml.TextToken:
			if inH3 {
				h3.WriteString(tok.Data)
			}
			if inA {
				aTitle.WriteString(tok.Data)
			}
		}
	}
	return out, nil
}

type chromeStamp string

func (s *chromeStamp) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		var x string
		if err := json.Unmarshal(b, &x); err != nil {
			return err
		}
		*s = chromeStamp(x)
		return nil
	}
	if string(b) == "null" {
		*s = ""
		return nil
	}
	*s = chromeStamp(b)
	return nil
}

type chromeNode struct {
	Name      string       `json:"name"`
	Type      string       `json:"type"`
	URL       string       `json:"url"`
	DateAdded chromeStamp  `json:"date_added"`
	Children  []chromeNode `json:"children"`
}

type chromeFile struct {
	Roots map[string]chromeNode `json:"roots"`
}

const chromeEpoch = 11644473600

func chromeTime(s chromeStamp) string {
	micros, err := strconv.ParseInt(strings.TrimSpace(string(s)), 10, 64)
	if err != nil || micros <= 0 {
		return ""
	}
	sec := micros/1_000_000 - chromeEpoch
	nsec := (micros % 1_000_000) * 1000
	return time.Unix(sec, nsec).UTC().Format(time.RFC3339)
}

func parseChromeBookmarks(b []byte) ([]Bookmark, error) {
	var f chromeFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, bad("that bookmarks file can't be read")
	}
	if f.Roots == nil {
		return nil, bad("that bookmarks file can't be read")
	}
	out := []Bookmark{}
	var walk func(n chromeNode, path []string) error
	walk = func(n chromeNode, path []string) error {
		if n.Type == "url" || (n.Type == "" && n.URL != "") {
			if !bookmarkAllowed(n.URL) {
				return nil
			}
			if len(out) >= 20000 {
				return bad("that file has more than 20,000 bookmarks")
			}
			out = append(out, bookmarkFromParts(n.URL, n.Name, strings.Join(path, " / "), chromeTime(n.DateAdded)))
			return nil
		}
		next := path
		if name := strings.TrimSpace(n.Name); name != "" && !(len(path) == 0 && isTopFolder(name)) {
			next = append(append([]string{}, path...), name)
			if len(next) > 50 {
				return bad("the folders are nested more than 50 deep")
			}
		}
		for _, c := range n.Children {
			if err := walk(c, next); err != nil {
				return err
			}
		}
		return nil
	}
	keys := make([]string, 0, len(f.Roots))
	for k := range f.Roots {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		rank := map[string]int{"bookmark_bar": 0, "other": 1, "synced": 2}
		ri, iok := rank[keys[i]]
		rj, jok := rank[keys[j]]
		if iok != jok {
			return iok
		}
		if iok {
			return ri < rj
		}
		return keys[i] < keys[j]
	})
	for _, k := range keys {
		if err := walk(f.Roots[k], nil); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ImportBookmarks stores a parsed list in one go, keeping the dates they came with.
func (h *Hub) ImportBookmarks(ctx context.Context, list []Bookmark) (added int, err error) {
	if len(list) > 20000 {
		list = list[:20000]
	}
	err = h.Vault.With(func(db *sql.DB) error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		for _, b := range list {
			u := strings.TrimSpace(b.URL)
			p, perr := url.Parse(u)
			if perr != nil || p.Host == "" || (strings.ToLower(p.Scheme) != "http" && strings.ToLower(p.Scheme) != "https") {
				continue
			}
			canonical := store.Canonical(u)
			site := b.Site
			if site == "" {
				if c, err := url.Parse(canonical); err == nil {
					site = strings.ToLower(c.Hostname())
				}
			}
			state := b.State
			if state != "new" && state != "read" && state != "failed" {
				state = "new"
			}
			at := time.Now().Unix()
			if t, perr := time.Parse(time.RFC3339, b.At); perr == nil && !t.IsZero() {
				at = t.Unix()
			}
			id := b.ID
			if id == "" {
				id = store.ID(canonical)
			}
			res, err := tx.ExecContext(ctx, `INSERT INTO bookmarks (id, url, title, site, folder, note, text, img, at, gone, state, tries)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, 0) ON CONFLICT DO NOTHING`,
				id, u, strings.TrimSpace(b.Title), site, strings.TrimSpace(b.Folder), strings.TrimSpace(b.Note), "", b.Img, at, state)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				added++
			}
		}
		return tx.Commit()
	})
	if err != nil {
		return 0, err
	}
	return added, nil
}

func (h *Hub) bookmarkRoutes(on route2) {
	open := func(f func(http.ResponseWriter, *http.Request) error) func(http.ResponseWriter, *http.Request) error {
		return func(w http.ResponseWriter, r *http.Request) error {
			if !h.Vault.State().Open {
				return vault.ErrLocked
			}
			return f(w, r)
		}
	}
	on("GET /api/bookmarks", open(func(w http.ResponseWriter, r *http.Request) error {
		q := r.URL.Query()
		list, folders, total, err := h.Bookmarks(r.Context(), q.Get("q"), q.Get("folder"), num(r, "at", 0), num(r, "n", 20), q.Get("removed") == "1")
		if err != nil {
			return err
		}
		return reply(w, map[string]any{"items": list, "folders": folders, "total": total})
	}))
	on("POST /api/bookmarks", open(func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ URL, Title, Folder, Note string }
		if err := read(w, r, &b); err != nil {
			return err
		}
		item, fresh, err := h.SaveBookmark(r.Context(), b.URL, b.Title, b.Folder, b.Note)
		if err != nil {
			return err
		}
		if fresh {
			go func() {
				ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
				defer cancel()
				if _, err := h.FetchBookmarks(ctx, 3); err != nil {
					h.Log.Info("bookmarks", "err", err)
				}
			}()
		}
		return reply(w, map[string]any{"item": item, "new": fresh})
	}))
	on("GET /api/bookmarks/{id}", open(func(w http.ResponseWriter, r *http.Request) error {
		item, text, err := h.ReadBookmark(r.Context(), r.PathValue("id"))
		if err != nil {
			return err
		}
		return reply(w, map[string]any{"item": item, "text": text})
	}))
	on("GET /api/bookmarks/{id}/picture", open(func(w http.ResponseWriter, r *http.Request) error {
		item, _, err := h.ReadBookmark(r.Context(), r.PathValue("id"))
		if err != nil || item.Img == "" {
			return errNoPicture
		}
		return passPicture(w, r, item.Img, 30*24*time.Hour)
	}))
	on("PATCH /api/bookmarks/{id}", open(func(w http.ResponseWriter, r *http.Request) error {
		var b struct{ Title, Folder, Note *string }
		if err := read(w, r, &b); err != nil {
			return err
		}
		if err := h.EditBookmark(r.Context(), r.PathValue("id"), b.Title, b.Folder, b.Note); err != nil {
			return err
		}
		return reply(w, map[string]bool{"ok": true})
	}))
	on("DELETE /api/bookmarks/{id}", open(func(w http.ResponseWriter, r *http.Request) error {
		if err := h.RemoveBookmark(r.Context(), r.PathValue("id"), true); err != nil {
			return err
		}
		return reply(w, map[string]bool{"ok": true})
	}))
	on("POST /api/bookmarks/{id}/restore", open(func(w http.ResponseWriter, r *http.Request) error {
		if err := h.RemoveBookmark(r.Context(), r.PathValue("id"), false); err != nil {
			return err
		}
		return reply(w, map[string]bool{"ok": true})
	}))
	on("POST /api/bookmarks/import", open(func(w http.ResponseWriter, r *http.Request) error {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<20))
		if err != nil {
			return bad("that file is too big or can't be read")
		}
		list, err := ParseBookmarks(b)
		if err != nil {
			return err
		}
		added, err := h.ImportBookmarks(r.Context(), list)
		if err != nil {
			return err
		}
		return reply(w, map[string]int{"added": added, "found": len(list)})
	}))
}

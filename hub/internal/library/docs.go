package library

import (
	"archive/zip"
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/reader"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

type Person struct {
	Name string `json:"name"`
	N    int    `json:"n"`
}

type DocView struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Title    string   `json:"title"`
	Ext      string   `json:"ext"`
	Size     int64    `json:"size"`
	State    string   `json:"state"`
	Note     string   `json:"note"`
	Words    int      `json:"words"`
	Sections int      `json:"sections"`
	Added    int64    `json:"added"`
	Taken    int64    `json:"taken"`
	Gone     int64    `json:"gone"`
	Closed   bool     `json:"closed"`
	People   []Person `json:"people,omitempty"`
}

const docCols = `id, kind, title, ext, size, state, note, words, sections, added, taken, gone, closed, people`

func scanDoc(r interface{ Scan(...any) error }) (DocView, error) {
	var d DocView
	var people string
	err := r.Scan(&d.ID, &d.Kind, &d.Title, &d.Ext, &d.Size, &d.State, &d.Note, &d.Words, &d.Sections, &d.Added, &d.Taken, &d.Gone, &d.Closed, &people)
	if err == nil && people != "" {
		_ = json.Unmarshal([]byte(people), &d.People)
	}
	return d, err
}

// Docs lists documents, chats and photos. It fails with vault.ErrLocked while the vault is locked.
func (l *Library) Docs(gone bool) ([]DocView, error) {
	out := []DocView{}
	where := `gone = 0`
	if gone {
		where = `gone > 0`
	}
	err := l.Vault.With(func(db *sql.DB) error {
		rows, err := db.Query(`SELECT ` + docCols + ` FROM docs WHERE parent = '' AND ` + where + ` ORDER BY added DESC, title`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			d, err := scanDoc(rows)
			if err != nil {
				return err
			}
			out = append(out, d)
		}
		return rows.Err()
	})
	return out, err
}

func (l *Library) Doc(id string) (d DocView, err error) {
	err = l.Vault.With(func(db *sql.DB) error {
		d, err = scanDoc(db.QueryRow(`SELECT `+docCols+` FROM docs WHERE id = ?`, id))
		if errors.Is(err, sql.ErrNoRows) {
			return os.ErrNotExist
		}
		return err
	})
	return
}

// AddDoc encrypts one arrived document, chat or photo and gets its words out.
func (l *Library) AddDoc(ctx context.Context, upload string, d Doc) error {
	in, err := l.take(upload)
	if err != nil {
		return err
	}
	return l.addDocFile(ctx, in.path, d, nil)
}

func words(s string) int { return len(strings.Fields(s)) }

var dated = regexp.MustCompile(`(20\d{2})[-_]?([01]\d)[-_]?([0-3]\d)`)

func takenAt(name string) int64 {
	if m := dated.FindStringSubmatch(name); m != nil {
		if t, err := time.Parse("20060102", m[1]+m[2]+m[3]); err == nil && t.Before(time.Now()) {
			return t.Unix()
		}
	}
	return 0
}

// addDocFile seals the file at from and removes the open one. beside finds the files that came with a chat.
func (l *Library) addDocFile(ctx context.Context, from string, d Doc, beside func(Entry) string) error {
	if !l.Vault.State().Open {
		return errLocked(l)
	}
	ext := extOf(d.File.Path)
	sha, size, err := hashFile(from)
	if err != nil {
		return err
	}
	var have string
	_ = l.Vault.With(func(db *sql.DB) error {
		return db.QueryRow(`SELECT id FROM docs WHERE sha = ? AND parent = ''`, sha).Scan(&have)
	})
	if have != "" {
		_ = l.Vault.With(func(db *sql.DB) error { _, err := db.Exec(`UPDATE docs SET gone = 0 WHERE id = ?`, have); return err })
		return os.Remove(from)
	}
	if d.Kind == "chat" {
		if err := l.addChat(ctx, from, sha, size, d, beside); err != nil {
			return err
		}
		return os.Remove(from)
	}
	tmp, err := os.MkdirTemp(l.Tmp, "read-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	res := reader.File(ctx, from, ext, tmp)
	name, err := l.seal(from)
	if err != nil {
		return err
	}
	n := 0
	for _, s := range res.Sections {
		n += words(s.Text)
	}
	err = l.Vault.With(func(db *sql.DB) error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		id := newID()
		if _, err := tx.Exec(`INSERT INTO docs (id, kind, title, ext, name, file, size, sha, state, note, words, sections, added, taken) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			id, d.Kind, cmp.Or(d.Title, path.Base(d.File.Path)), ext, path.Base(d.File.Path), name, size, sha, res.State, res.Note, n, len(res.Sections), time.Now().Unix(), takenAt(d.File.Path)); err != nil {
			return err
		}
		for k, s := range res.Sections {
			if _, err := tx.Exec(`INSERT INTO sections (doc, n, label, text) VALUES (?,?,?,?)`, id, k, s.Label, s.Text); err != nil {
				return err
			}
		}
		return tx.Commit()
	})
	if err != nil {
		_ = l.Vault.Remove(name)
		return err
	}
	return os.Remove(from)
}

func errLocked(l *Library) error { return l.Vault.With(func(*sql.DB) error { return nil }) }

func (l *Library) seal(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return l.Vault.Seal(f)
}

const chatLimit = 200 << 20 // the text of one chat, unpacked

func (l *Library) addChat(ctx context.Context, from, sha string, size int64, d Doc, beside func(Entry) string) error {
	var raw []byte
	type side struct {
		name string
		open func() (io.ReadCloser, error)
	}
	var sides []side
	if extOf(d.File.Path) == "zip" {
		z, err := zip.OpenReader(from)
		if err != nil {
			return errors.New("The zip is broken.")
		}
		defer z.Close()
		var text *zip.File
		for _, f := range z.File {
			if strings.HasSuffix(strings.ToLower(f.Name), ".txt") && (text == nil || strings.HasSuffix(strings.ToLower(f.Name), "_chat.txt")) {
				text = f
			}
		}
		if text == nil {
			return errors.New("There's no chat in this zip.")
		}
		r, err := text.Open()
		if err != nil {
			return err
		}
		raw, err = io.ReadAll(io.LimitReader(r, chatLimit))
		r.Close()
		if err != nil {
			return err
		}
		for _, f := range z.File {
			if f != text && !f.FileInfo().IsDir() {
				sides = append(sides, side{path.Base(f.Name), f.Open})
			}
		}
	} else {
		b, err := os.ReadFile(from)
		if err != nil {
			return err
		}
		raw = b
		if beside != nil {
			for _, e := range d.Files {
				sides = append(sides, side{path.Base(e.Path), func() (io.ReadCloser, error) { return os.Open(beside(e)) }})
			}
		}
	}
	next := reader.Chat(reader.Decode(raw))
	if len(next) == 0 {
		return errors.New("This doesn't look like a WhatsApp export.")
	}
	id, old, err := l.chat(d.Title)
	if err != nil {
		return err
	}
	all, _ := reader.Merge(old, next)
	name, err := l.seal(from)
	if err != nil {
		return err
	}
	count := map[string]int{}
	n := 0
	for _, m := range all {
		if m.Who != "" {
			count[m.Who]++
		}
		n += words(m.Text)
	}
	people := make([]Person, 0, len(count))
	for k, v := range count {
		people = append(people, Person{k, v})
	}
	slices.SortFunc(people, func(a, b Person) int { return cmp.Or(b.N-a.N, strings.Compare(a.Name, b.Name)) })
	pj, _ := json.Marshal(people)
	err = l.Vault.With(func(db *sql.DB) error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		now := time.Now().Unix()
		if id == "" {
			id = newID()
			_, err = tx.Exec(`INSERT INTO docs (id, kind, title, ext, name, file, size, sha, state, words, sections, added, taken, people) VALUES (?, 'chat', ?, ?, ?, ?, ?, ?, 'read', ?, ?, ?, ?, ?)`, id, d.Title, extOf(d.File.Path), path.Base(d.File.Path), name, size, sha, n, len(all), now, all[len(all)-1].At, string(pj))
		} else {
			_, err = tx.Exec(`UPDATE docs SET file = ?, name = ?, ext = ?, size = ?, sha = ?, words = ?, sections = ?, added = ?, taken = ?, people = ?, gone = 0 WHERE id = ?`, name, path.Base(d.File.Path), extOf(d.File.Path), size, sha, n, len(all), now, all[len(all)-1].At, string(pj), id)
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM sections WHERE doc = ?`, id); err != nil {
			return err
		}
		ins, err := tx.Prepare(`INSERT INTO sections (doc, n, label, who, at, file, text) VALUES (?,?,?,?,?,?,?)`)
		if err != nil {
			return err
		}
		defer ins.Close()
		for k, m := range all {
			label := cmp.Or(m.Who, "Notice") + ", " + time.Unix(m.At, 0).UTC().Format("2 Jan 2006, 15:04")
			text := m.Text
			if text == "" && m.Gone != "" {
				text = "[" + m.Gone + " left out of the export]"
			}
			if _, err := ins.Exec(id, k, label, m.Who, m.At, m.File, text); err != nil {
				return err
			}
		}
		return tx.Commit()
	})
	if err != nil {
		_ = l.Vault.Remove(name)
		return err
	}
	for _, s := range sides {
		if err := l.addSide(id, s.name, s.open); err != nil {
			l.Log.Warn("a chat's picture didn't come in", "err", err)
		}
		if beside != nil {
			for _, e := range d.Files {
				if path.Base(e.Path) == s.name {
					os.Remove(beside(e))
				}
			}
		}
	}
	return nil
}

func (l *Library) addSide(chat, name string, open func() (io.ReadCloser, error)) error {
	id := store.ID(chat, name)
	var n int
	if err := l.Vault.With(func(db *sql.DB) error { return db.QueryRow(`SELECT count(*) FROM docs WHERE id = ?`, id).Scan(&n) }); err != nil || n > 0 {
		return err
	}
	r, err := open()
	if err != nil {
		return err
	}
	defer r.Close()
	c := &counter{r: r}
	f, err := l.Vault.Seal(c)
	if err != nil {
		return err
	}
	return l.Vault.With(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO docs (id, kind, title, ext, name, file, size, sha, state, added, parent) VALUES (?, 'media', ?, ?, ?, ?, ?, '', 'names', ?, ?)`, id, name, extOf(name), name, f, c.n, time.Now().Unix(), chat)
		return err
	})
}

type counter struct {
	r io.Reader
	n int64
}

func (c *counter) Read(b []byte) (int, error) { n, err := c.r.Read(b); c.n += int64(n); return n, err }

// AddSide stores a picture or voice note that arrived beside a chat.
func (l *Library) AddSide(upload, chatTitle, name string) error {
	in, err := l.take(upload)
	if err != nil {
		return err
	}
	defer os.Remove(in.path)
	id, _, err := l.chat(chatTitle)
	if err != nil {
		return err
	}
	if id == "" {
		return ErrUnknown
	}
	return l.addSide(id, path.Base(name), func() (io.ReadCloser, error) { return os.Open(in.path) })
}

func (l *Library) chat(title string) (id string, old []reader.Message, err error) {
	err = l.Vault.With(func(db *sql.DB) error {
		if err := db.QueryRow(`SELECT id FROM docs WHERE kind = 'chat' AND title = ? AND parent = '' ORDER BY added DESC LIMIT 1`, title).Scan(&id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		}
		rows, err := db.Query(`SELECT at, who, text, file FROM sections WHERE doc = ? ORDER BY n`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var m reader.Message
			if err := rows.Scan(&m.At, &m.Who, &m.Text, &m.File); err != nil {
				return err
			}
			if k, ok := strings.CutSuffix(m.Text, " left out of the export]"); ok && strings.HasPrefix(k, "[") {
				m.Text, m.Gone = "", k[1:]
			}
			old = append(old, m)
		}
		return rows.Err()
	})
	return
}

type SectionView struct {
	N     int    `json:"n"`
	Label string `json:"label"`
	Who   string `json:"who,omitempty"`
	At    int64  `json:"at,omitempty"`
	File  string `json:"file,omitempty"`
	Text  string `json:"text"`
}

// Sections gives pages or messages from up to n of them, starting at from.
func (l *Library) Sections(doc string, from, n int) ([]SectionView, error) {
	out := []SectionView{}
	err := l.Vault.With(func(db *sql.DB) error {
		rows, err := db.Query(`SELECT n, label, who, at, file, text FROM sections WHERE doc = ? AND n >= ? ORDER BY n LIMIT ?`, doc, from, n)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var s SectionView
			if err := rows.Scan(&s.N, &s.Label, &s.Who, &s.At, &s.File, &s.Text); err != nil {
				return err
			}
			if s.File != "" {
				s.File = store.ID(doc, s.File) + "." + extOf(s.File)
			}
			out = append(out, s)
		}
		return rows.Err()
	})
	return out, err
}

type Hit struct {
	Doc   string `json:"doc"`
	Title string `json:"title"`
	Kind  string `json:"kind"`
	N     int    `json:"n"`
	Label string `json:"label"`
	// Snip has the matching words between the control characters 1 and 2.
	Snip string `json:"snip"`
}

// Find looks for words inside documents and chats. With open set, only in those an assistant may read.
func (l *Library) Find(q, doc string, open bool, most int) ([]Hit, error) {
	out := []Hit{}
	try := func(m string) error {
		if m == "" {
			return nil
		}
		return l.Vault.With(func(db *sql.DB) error {
			rows, err := db.Query(`SELECT d.id, d.title, d.kind, s.n, s.label, snippet(sections_fts, 1, char(1), char(2), '...', 24)
				FROM sections_fts f JOIN sections s ON s.id = f.rowid JOIN docs d ON d.id = s.doc
				WHERE sections_fts MATCH ? AND d.gone = 0 AND (? = '' OR d.id = ?) AND (? = 0 OR d.closed = 0) ORDER BY bm25(sections_fts, 0.5, 1) LIMIT ?`, m, doc, doc, open, most)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var h Hit
				if err := rows.Scan(&h.Doc, &h.Title, &h.Kind, &h.N, &h.Label, &h.Snip); err != nil {
					return err
				}
				out = append(out, h)
			}
			return rows.Err()
		})
	}
	if err := try(store.Match(q, false)); err != nil || len(out) > 0 {
		return out, err
	}
	// Nothing has every word, so take the ones with most of them.
	return out, try(store.Match(q, true))
}

// OpenDoc gives the file itself, decrypted as it's read.
func (l *Library) OpenDoc(id string) (io.ReadSeekCloser, string, string, error) {
	var file, name, ext string
	err := l.Vault.With(func(db *sql.DB) error {
		return db.QueryRow(`SELECT file, name, ext FROM docs WHERE id = ?`, id).Scan(&file, &name, &ext)
	})
	if errors.Is(err, sql.ErrNoRows) {
		err = os.ErrNotExist
	}
	if err != nil {
		return nil, "", "", err
	}
	r, err := l.Vault.Unseal(file)
	if err != nil {
		return nil, "", "", err
	}
	return r, name, ext, nil
}

// MarkDoc removes, restores, closes or opens a document. Only the owner's own screen calls it.
func (l *Library) MarkDoc(id, what string) error {
	set := map[string]string{"remove": `gone = unixepoch()`, "restore": `gone = 0`, "close": `closed = 1`, "open": `closed = 0`}[what]
	if set == "" {
		return ErrUnknown
	}
	return l.Vault.With(func(db *sql.DB) error {
		r, err := db.Exec(`UPDATE docs SET `+set+` WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return os.ErrNotExist
		}
		return nil
	})
}

// EmptyDocs deletes for good what the owner removed more than 30 days ago.
func (l *Library) EmptyDocs(now time.Time) error {
	var files []string
	err := l.Vault.With(func(db *sql.DB) error {
		old := now.Add(-Bin).Unix()
		rows, err := db.Query(`SELECT file FROM docs WHERE (gone > 0 AND gone < ?) OR parent IN (SELECT id FROM docs WHERE gone > 0 AND gone < ?)`, old, old)
		if err != nil {
			return err
		}
		for rows.Next() {
			var f string
			if err := rows.Scan(&f); err != nil {
				rows.Close()
				return err
			}
			files = append(files, f)
		}
		rows.Close()
		if _, err := db.Exec(`DELETE FROM docs WHERE parent IN (SELECT id FROM docs WHERE gone > 0 AND gone < ?)`, old); err != nil {
			return err
		}
		_, err = db.Exec(`DELETE FROM docs WHERE gone > 0 AND gone < ?`, old)
		return err
	})
	if err != nil {
		return err
	}
	for _, f := range files {
		_ = l.Vault.Remove(filepath.Base(f))
	}
	return nil
}

// AddText keeps a piece of writing as a file. It gives the file's id, and whether the same text was there already.
func (l *Library) AddText(ctx context.Context, title, text string) (id string, had bool, err error) {
	if !l.Vault.State().Open {
		return "", false, errLocked(l)
	}
	f, err := os.CreateTemp(l.Tmp, "note-")
	if err != nil {
		return "", false, err
	}
	defer os.Remove(f.Name())
	if _, err = f.WriteString(text); err == nil {
		err = f.Close()
	}
	if err != nil {
		return "", false, err
	}
	sha, size, err := hashFile(f.Name())
	if err != nil {
		return "", false, err
	}
	find := func() error {
		return l.Vault.With(func(db *sql.DB) error {
			return db.QueryRow(`SELECT id FROM docs WHERE sha = ? AND parent = '' AND gone = 0`, sha).Scan(&id)
		})
	}
	if find() == nil {
		return id, true, nil
	}
	name := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, title) + ".md"
	if err := l.addDocFile(ctx, f.Name(), Doc{Kind: "document", Title: title, File: Entry{Path: name, Size: size}, Size: size}, nil); err != nil {
		return "", false, err
	}
	return id, false, find()
}

// Asked narrows a search through chats and documents down. Empty fields ask nothing.
type Asked struct {
	Text, Doc, Who string
	Since, Until   int64
	// Open leaves out what the owner closed to assistants.
	Open  bool
	At, N int
}

// Messages finds pages and messages by words, by who wrote them and by day. Times are the phone's own clock.
func (l *Library) Messages(a Asked) (out []Hit, total int, err error) {
	out = []Hit{}
	where, args := []string{`d.gone = 0`}, []any{}
	add := func(s string, v ...any) { where, args = append(where, s), append(args, v...) }
	if a.Open {
		add(`d.closed = 0`)
	}
	if a.Doc != "" {
		add(`d.id = ?`, a.Doc)
	}
	if a.Who != "" {
		// The other side of a chat is often only named in its title.
		add(`(s.who = ? COLLATE NOCASE OR s.who LIKE ? OR s.who <> '' AND d.title LIKE ?)`, a.Who, "%"+a.Who+"%", "%"+a.Who+"%")
	}
	if a.Since > 0 {
		add(`s.at >= ?`, a.Since)
	}
	if a.Until > 0 {
		add(`s.at > 0 AND s.at < ?`, a.Until)
	}
	try := func(match string) error {
		from, snip, order, w, v := `sections s JOIN docs d ON d.id = s.doc`, `substr(s.text, 1, 400)`, `s.at DESC, s.n DESC`, where, args
		if match != "" {
			from = `sections_fts f JOIN sections s ON s.id = f.rowid JOIN docs d ON d.id = s.doc`
			snip, order = `snippet(sections_fts, 1, char(1), char(2), '...', 40)`, `bm25(sections_fts, 0.5, 1)`
			w, v = append([]string{`sections_fts MATCH ?`}, where...), append([]any{match}, args...)
		}
		cond := ` FROM ` + from + ` WHERE ` + strings.Join(w, " AND ")
		return l.Vault.With(func(db *sql.DB) error {
			if err := db.QueryRow(`SELECT count(*)`+cond, v...).Scan(&total); err != nil {
				return err
			}
			rows, err := db.Query(`SELECT d.id, d.title, d.kind, s.n, s.label, `+snip+cond+` ORDER BY `+order+` LIMIT ? OFFSET ?`, append(slices.Clone(v), min(max(a.N, 1), 100), max(a.At, 0))...)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var h Hit
				if err := rows.Scan(&h.Doc, &h.Title, &h.Kind, &h.N, &h.Label, &h.Snip); err != nil {
					return err
				}
				out = append(out, h)
			}
			return rows.Err()
		})
	}
	if strings.TrimSpace(a.Text) == "" {
		return out, total, try("")
	}
	for _, loose := range []bool{false, true} {
		m := store.Match(a.Text, loose)
		if m == "" {
			break
		}
		if err := try(m); err != nil || total > 0 {
			return out, total, err
		}
	}
	return out, 0, nil
}

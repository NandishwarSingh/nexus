package library

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/store"
	"github.com/NandishwarSingh/nexus/hub/internal/vault"
)

var (
	ErrOffset   = errors.New("send from where the last piece ended")
	ErrChecksum = errors.New("that piece was damaged on the way")
	ErrFull     = errors.New("there isn't enough space for that")
	ErrUnknown  = errors.New("no such upload")
)

// Spare stays free on the disk whatever happens.
const Spare = 40e9

type Library struct {
	DB    *store.DB
	Vault *vault.Vault
	Log   *slog.Logger
	// Dir holds files/, incoming/, drop/ and art/. Tmp is in memory.
	Dir, Tmp string

	mu      sync.Mutex
	pending map[string]*incoming
	wake    chan struct{}
}

type incoming struct {
	mu       sync.Mutex
	path     string
	size, at int64
	personal bool
}

func New(db *store.DB, v *vault.Vault, dir, tmp string, log *slog.Logger) (*Library, error) {
	l := &Library{DB: db, Vault: v, Log: log, Dir: dir, Tmp: tmp, pending: map[string]*incoming{}, wake: make(chan struct{}, 1)}
	for _, d := range []string{"files", "incoming", "drop", "art"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			return nil, err
		}
	}
	return l, os.MkdirAll(tmp, 0o700)
}

func (l *Library) at(parts ...string) string {
	return filepath.Join(append([]string{l.Dir}, parts...)...)
}

// File is where a stored film or song lies on the disk.
func (l *Library) File(sha string) string { return l.at("files", sha[:2], sha) }

// Free says how much may still be added.
func (l *Library) Free() int64 {
	var s syscall.Statfs_t
	if err := syscall.Statfs(l.Dir, &s); err != nil {
		return 0
	}
	return max(0, int64(s.Bavail)*int64(s.Bsize)-int64(Spare))
}

/* --------------------------------------------------------------- receiving -- */

// Key names one file of an upload, so a cut connection can carry on where it was.
func Key(e Entry, changed int64) string {
	h := sha256.Sum256(fmt.Appendf(nil, "%s\x00%d\x00%d", e.Path, e.Size, changed))
	return hex.EncodeToString(h[:16])
}

func (l *Library) open(key string, size int64, personal bool) (*incoming, error) {
	if len(key) != 32 || strings.Trim(key, "0123456789abcdef") != "" || size < 0 {
		return nil, ErrUnknown
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if in := l.pending[key]; in != nil {
		if in.size != size {
			return nil, ErrUnknown
		}
		return in, nil
	}
	if size > l.Free() {
		return nil, ErrFull
	}
	// Personal files wait in memory-backed space when they are small enough, and on the disk otherwise.
	dir := l.at("incoming")
	if personal && size < 300e6 {
		dir = l.Tmp
	}
	in := &incoming{path: filepath.Join(dir, key), size: size, personal: personal}
	if st, err := os.Stat(in.path); err == nil && st.Size() <= size {
		in.at = st.Size()
	}
	l.pending[key] = in
	return in, nil
}

// Offset says how much of a file has arrived.
func (l *Library) Offset(key string, size int64, personal bool) (int64, error) {
	in, err := l.open(key, size, personal)
	if err != nil {
		return 0, err
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.at, nil
}

// Write adds one piece. sum is the piece's SHA-256, checked before it counts.
func (l *Library) Write(key string, size, offset int64, personal bool, sum string, r io.Reader) (int64, error) {
	in, err := l.open(key, size, personal)
	if err != nil {
		return 0, err
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	if offset != in.at {
		return in.at, ErrOffset
	}
	f, err := os.OpenFile(in.path, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return in.at, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return in.at, err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(r, size-offset))
	if err == nil && sum != "" && hex.EncodeToString(h.Sum(nil)) != strings.ToLower(sum) {
		err = ErrChecksum
	}
	if err != nil {
		_ = f.Truncate(in.at)
		return in.at, err
	}
	in.at += n
	return in.at, nil
}

func (l *Library) take(key string) (*incoming, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	in := l.pending[key]
	if in == nil {
		return nil, ErrUnknown
	}
	if in.at != in.size {
		return nil, ErrOffset
	}
	delete(l.pending, key)
	return in, nil
}

/* ----------------------------------------------------------------- storing -- */

func newID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}

// keep moves a file into the library under its own checksum. The same file twice takes the space of one.
func (l *Library) keep(ctx context.Context, path string) (string, error) {
	sha, n, err := hashFile(path)
	if err != nil {
		return "", err
	}
	to := l.File(sha)
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return "", err
	}
	if _, err := os.Stat(to); err == nil {
		err = os.Remove(path)
		if err != nil {
			return "", err
		}
	} else if err := move(path, to); err != nil {
		return "", err
	}
	_, err = l.DB.ExecContext(ctx, `INSERT INTO files (sha, size, added, checked) VALUES (?, ?, ?, ?) ON CONFLICT (sha) DO UPDATE SET bad = 0`, sha, n, time.Now().Unix(), time.Now().Unix())
	return sha, err
}

func move(from, to string) error {
	if err := os.Rename(from, to); err == nil {
		return nil
	}
	a, err := os.Open(from)
	if err != nil {
		return err
	}
	defer a.Close()
	b, err := os.OpenFile(to+".new", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err = io.Copy(b, a); err == nil {
		err = b.Sync()
	}
	if e := b.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(to + ".new")
		return err
	}
	if err := os.Rename(to+".new", to); err != nil {
		return err
	}
	return os.Remove(from)
}

func same(a, b string) bool { return key(a) == key(b) }

// AddPart stores one arrived film, episode or song, in the work it belongs to.
func (l *Library) AddPart(ctx context.Context, upload string, w Work, p Part) (string, error) {
	in, err := l.take(upload)
	if err != nil {
		return "", err
	}
	return l.addPart(ctx, in.path, w, p)
}

func (l *Library) addPart(ctx context.Context, path string, w Work, p Part) (string, error) {
	if w.Kind != "film" && w.Kind != "series" && w.Kind != "album" {
		return "", fmt.Errorf("no such kind: %q", w.Kind)
	}
	sha, err := l.keep(ctx, path)
	if err != nil {
		return "", err
	}
	tx, err := l.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	id := ""
	rows, err := tx.QueryContext(ctx, `SELECT id, title, by, year FROM works WHERE kind = ? AND gone = 0`, w.Kind)
	if err != nil {
		return "", err
	}
	for rows.Next() {
		var x, title, by string
		var year int
		if err := rows.Scan(&x, &title, &by, &year); err != nil {
			rows.Close()
			return "", err
		}
		if same(title, w.Title) && same(by, w.By) && (w.Kind != "film" || year == w.Year) {
			id = x
		}
	}
	rows.Close()
	now := time.Now().Unix()
	if id == "" {
		id = newID()
		// Own things stay out of the feed until their switch is turned on.
		if _, err := tx.ExecContext(ctx, `INSERT INTO works (id, kind, title, by, year, quality, langs, added, quiet) VALUES (?,?,?,?,?,?,?,?,1)`, id, w.Kind, w.Title, w.By, w.Year, w.Quality, strings.Join(w.Langs, ", "), now); err != nil {
			return "", err
		}
	} else if _, err := tx.ExecContext(ctx, `UPDATE works SET added = ? WHERE id = ?`, now, id); err != nil {
		return "", err
	}
	var have string
	if err := tx.QueryRowContext(ctx, `SELECT id FROM parts WHERE work = ? AND file = ?`, id, sha).Scan(&have); err == nil {
		return have, tx.Commit()
	}
	part := newID()
	if _, err := tx.ExecContext(ctx, `INSERT INTO parts (id, work, title, by, season, episode, track, file, name) VALUES (?,?,?,?,?,?,?,?,?)`, part, id, p.Title, p.By, p.Season, p.Episode, p.Track, sha, filepath.Base(p.File.Path)); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	l.nudge()
	return part, nil
}

// AddBeside stores a cover or subtitles that lay next to a film.
func (l *Library) AddBeside(ctx context.Context, upload, part, kind, name string) error {
	in, err := l.take(upload)
	if err != nil {
		return err
	}
	defer os.Remove(in.path)
	return l.addBeside(ctx, in.path, part, kind, name)
}

func (l *Library) addBeside(ctx context.Context, path, part, kind, name string) error {
	var work string
	if err := l.DB.QueryRowContext(ctx, `SELECT work FROM parts WHERE id = ?`, part).Scan(&work); err != nil {
		return err
	}
	if kind == "cover" {
		out := work + ".jpg"
		if err := ffmpeg(ctx, "-i", path, "-frames:v", "1", "-vf", "scale='min(900,iw)':-2", "-q:v", "3", l.at("art", out)); err != nil {
			return err
		}
		_, err := l.DB.ExecContext(ctx, `UPDATE works SET cover = ? WHERE id = ?`, out, work)
		return err
	}
	out := part + "-" + newID()[:6] + ".vtt"
	if err := ffmpeg(ctx, "-sub_charenc", "UTF-8", "-i", path, l.at("art", out)); err != nil {
		if err := ffmpeg(ctx, "-sub_charenc", "CP1252", "-i", path, l.at("art", out)); err != nil {
			return err
		}
	}
	label := "Subtitles"
	for code, lang := range map[string]string{"en": "English", "eng": "English", "english": "English", "hi": "Hindi", "hin": "Hindi", "hindi": "Hindi"} {
		b := strings.ToLower(bare(name))
		if b == code || strings.HasSuffix(b, "."+code) || strings.HasSuffix(b, "_"+code) || strings.HasSuffix(b, " "+code) {
			label = lang
		}
	}
	_, err := l.DB.ExecContext(ctx, `UPDATE parts SET subs = subs || ? WHERE id = ?`, out+"|"+label+"\n", part)
	return err
}

/* ------------------------------------------------------- making it playable -- */

func ffmpeg(ctx context.Context, args ...string) error {
	c := exec.CommandContext(ctx, "nice", append([]string{"-n", "10", "ffmpeg", "-v", "error", "-nostdin", "-y"}, args...)...)
	b, err := c.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg: %s", strings.TrimSpace(string(b[max(0, len(b)-300):])))
	}
	return nil
}

type probe struct {
	Format struct {
		Name     string `json:"format_name"`
		Duration string `json:"duration"`
		BitRate  string `json:"bit_rate"`
	} `json:"format"`
	Streams []struct {
		Type        string `json:"codec_type"`
		Codec       string `json:"codec_name"`
		Pix         string `json:"pix_fmt"`
		Tag         string `json:"codec_tag_string"`
		Disposition struct {
			Picture int `json:"attached_pic"`
		} `json:"disposition"`
	} `json:"streams"`
}

func look(ctx context.Context, path string) (probe, error) {
	var p probe
	b, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_format", "-show_streams", "-of", "json", path).Output()
	if err != nil {
		return p, errors.New("This file is broken or isn't really a video or song.")
	}
	return p, json.Unmarshal(b, &p)
}

func (l *Library) nudge() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// Run gets new films and songs ready, one at a time, and takes in what's put in the drop folder.
func (l *Library) Run(ctx context.Context) {
	l.nudge()
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	seen := map[string]int64{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			l.drop(ctx, seen)
		case <-l.wake:
		}
		for ctx.Err() == nil && l.prepare(ctx) {
		}
	}
}

func (l *Library) prepare(ctx context.Context) bool {
	var id, file, name, kind, work, cover string
	err := l.DB.QueryRowContext(ctx, `SELECT p.id, p.file, p.name, w.kind, w.id, w.cover FROM parts p JOIN works w ON w.id = p.work WHERE p.state = 'new' ORDER BY p.rowid LIMIT 1`).Scan(&id, &file, &name, &kind, &work, &cover)
	if err != nil {
		return false
	}
	src := l.File(file)
	state, note, play, img := "ready", "", "", ""
	p, err := look(ctx, src)
	secs, _ := strconv.ParseFloat(p.Format.Duration, 64)
	video, audio, art, pix, tag := "", "", false, "", ""
	for _, s := range p.Streams {
		switch {
		case s.Type == "video" && (s.Disposition.Picture == 1 || kind == "album"):
			art = true
		case s.Type == "video" && video == "":
			video, pix, tag = s.Codec, s.Pix, s.Tag
		case s.Type == "audio" && audio == "":
			audio = s.Codec
		}
	}
	switch {
	case err != nil:
		state, note = "broken", err.Error()
	case kind == "album":
		if art {
			img = id + ".jpg"
			if ffmpeg(ctx, "-i", src, "-an", "-frames:v", "1", "-vf", "scale='min(700,iw)':-2", "-q:v", "3", l.at("art", img)) != nil {
				img = ""
			}
		}
		if ok := audio == "mp3" || audio == "aac" && strings.Contains(p.Format.Name, "mp4") || audio == "flac" && p.Format.Name == "flac"; !ok {
			play = file + ".play.m4a"
			err = ffmpeg(ctx, "-i", src, "-vn", "-c:a", "aac", "-b:a", "192k", "-movflags", "+faststart", l.at("files", file[:2], play+".new.m4a"))
		}
	default:
		img = id + ".jpg"
		if ffmpeg(ctx, "-ss", strconv.FormatFloat(min(secs*0.12, 600), 'f', 1, 64), "-i", src, "-frames:v", "1", "-vf", "scale='min(1280,iw)':-2", "-q:v", "4", l.at("art", img)) != nil {
			img = ""
		}
		rate, _ := strconv.Atoi(p.Format.BitRate)
		okVideo := (video == "h264" && pix == "yuv420p") || (video == "hevc" && tag == "hvc1")
		okAudio := audio == "aac" || audio == "mp3" || audio == ""
		// Above 9 Mbit/s it wouldn't get through the home's upload link.
		if fits := rate < 9_000_000; !(okVideo && okAudio && fits && strings.Contains(p.Format.Name, "mp4")) {
			play = file + ".play.mp4"
			a := []string{"-i", src, "-map", "0:v:0", "-map", "0:a:0?", "-sn", "-dn"}
			if okVideo && fits {
				a = append(a, "-c:v", "copy")
			} else {
				a = append(a, "-c:v", "h264_nvenc", "-preset", "p5", "-rc", "vbr", "-cq", "23", "-maxrate", "7M", "-bufsize", "14M", "-pix_fmt", "yuv420p", "-vf", "scale='min(1920,iw)':-2")
			}
			if okAudio {
				a = append(a, "-c:a", "copy")
			} else {
				a = append(a, "-c:a", "aac", "-b:a", "192k", "-ac", "2")
			}
			out := l.at("files", file[:2], play+".new.mp4")
			a = append(a, "-movflags", "+faststart", out)
			if _, e := l.DB.ExecContext(ctx, `UPDATE parts SET note = 'Getting ready for the phone' WHERE id = ?`, id); e != nil {
				l.Log.Warn("library", "err", e)
			}
			if err = ffmpeg(ctx, a...); err != nil && slices.Contains(a, "h264_nvenc") && ctx.Err() == nil {
				// Without the graphics card the processor does it, slower.
				k := slices.Index(a, "h264_nvenc")
				b := slices.Concat(a[:k], []string{"libx264", "-preset", "veryfast", "-crf", "22", "-maxrate", "7M", "-bufsize", "14M"}, a[slices.Index(a, "-pix_fmt"):])
				err = ffmpeg(ctx, b...)
			}
		}
	}
	if ctx.Err() != nil {
		return false
	}
	if play != "" {
		ext := filepath.Ext(play)
		tmp := l.at("files", file[:2], play+".new"+ext)
		if err == nil {
			err = os.Rename(tmp, l.at("files", file[:2], play))
		}
		if err != nil {
			os.Remove(tmp)
			state, note, play = "broken", "This one couldn't be made playable. The file itself is safe.", ""
			l.Log.Warn("couldn't convert", "file", name, "err", err)
		}
	}
	if _, err := l.DB.ExecContext(ctx, `UPDATE parts SET state = ?, note = ?, play = ?, len = ?, img = ? WHERE id = ?`, state, note, play, secs, img, id); err != nil {
		l.Log.Warn("library", "err", err)
		return false
	}
	if cover == "" && img != "" {
		_, _ = l.DB.ExecContext(ctx, `UPDATE works SET cover = ? WHERE id = ? AND cover = ''`, img, work)
	}
	return true
}

// drop takes in files put in the drop folder once they've stopped growing.
func (l *Library) drop(ctx context.Context, seen map[string]int64) {
	root := l.at("drop")
	var list []Entry
	busy := false
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if seen[rel] != st.Size() || time.Since(st.ModTime()) < 15*time.Second {
			busy = true
		}
		seen[rel] = st.Size()
		list = append(list, Entry{rel, st.Size()})
		return nil
	})
	if busy || len(list) == 0 {
		return
	}
	clear(seen)
	s := Sort(list)
	for _, w := range s.Works {
		for _, p := range w.Parts {
			id, err := l.addPart(ctx, filepath.Join(root, p.File.Path), w, p)
			if err != nil {
				l.Log.Warn("drop folder", "file", p.File.Path, "err", err)
				return
			}
			for _, x := range p.Subs {
				if l.addBeside(ctx, filepath.Join(root, x.Path), id, "subs", x.Path) == nil {
					os.Remove(filepath.Join(root, x.Path))
				}
			}
			if w.Cover != nil {
				if l.addBeside(ctx, filepath.Join(root, w.Cover.Path), id, "cover", w.Cover.Path) == nil {
					os.Remove(filepath.Join(root, w.Cover.Path))
				}
				w.Cover = nil
			}
		}
	}
	for _, d := range s.Docs {
		if err := l.addDocFile(ctx, filepath.Join(root, d.File.Path), d, func(e Entry) string { return filepath.Join(root, e.Path) }); err != nil {
			if !errors.Is(err, vault.ErrLocked) {
				l.Log.Warn("drop folder", "err", err)
			}
			return
		}
	}
	l.DB.Note(ctx, "library", "From the drop folder: "+tookIn(len(s.Works), "film, series or album", "films, series and albums")+" and "+tookIn(len(s.Docs), "file", "files"))
	for _, x := range s.Left {
		if x.Why == "System file" {
			os.Remove(filepath.Join(root, x.File.Path))
		}
	}
	emptyDirs(root)
}

func emptyDirs(root string) {
	var dirs []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() && p != root {
			dirs = append(dirs, p)
		}
		return nil
	})
	slices.SortFunc(dirs, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	for _, d := range dirs {
		os.Remove(d) // only works when it's empty
	}
}

/* -------------------------------------------------------- the lists on screen -- */

type PartView struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	By      string   `json:"by"`
	Season  int      `json:"season"`
	Episode int      `json:"episode"`
	Track   int      `json:"track"`
	Len     float64  `json:"len"`
	Img     string   `json:"img"`
	State   string   `json:"state"`
	Note    string   `json:"note"`
	Size    int64    `json:"size"`
	Subs    []string `json:"subs"`
}

type WorkView struct {
	ID      string     `json:"id"`
	Kind    string     `json:"kind"`
	Title   string     `json:"title"`
	By      string     `json:"by"`
	Year    int        `json:"year"`
	Quality string     `json:"quality"`
	Langs   string     `json:"langs"`
	Cover   string     `json:"cover"`
	Added   int64      `json:"added"`
	Quiet   bool       `json:"quiet"`
	Topic   string     `json:"topic"`
	Gone    int64      `json:"gone"`
	Size    int64      `json:"size"`
	Parts   []PartView `json:"parts"`
}

func (l *Library) Works(ctx context.Context, gone bool) ([]WorkView, error) {
	where := `w.gone = 0`
	if gone {
		where = `w.gone > 0`
	}
	rows, err := l.DB.QueryContext(ctx, `SELECT w.id, w.kind, w.title, w.by, w.year, w.quality, w.langs, w.cover, w.added, w.quiet, w.topic, w.gone, p.id, p.title, p.by, p.season, p.episode, p.track, p.len, p.img, p.state, p.note, p.subs, f.size
		FROM works w JOIN parts p ON p.work = w.id JOIN files f ON f.sha = p.file WHERE `+where+` ORDER BY w.added DESC, w.id, p.season, p.episode, CASE p.track WHEN 0 THEN 999 ELSE p.track END, p.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WorkView{}
	for rows.Next() {
		var w WorkView
		var p PartView
		var subs string
		if err := rows.Scan(&w.ID, &w.Kind, &w.Title, &w.By, &w.Year, &w.Quality, &w.Langs, &w.Cover, &w.Added, &w.Quiet, &w.Topic, &w.Gone, &p.ID, &p.Title, &p.By, &p.Season, &p.Episode, &p.Track, &p.Len, &p.Img, &p.State, &p.Note, &subs, &p.Size); err != nil {
			return nil, err
		}
		p.Subs = strings.Fields(strings.ReplaceAll(subs, "\n", " "))
		if n := len(out); n == 0 || out[n-1].ID != w.ID {
			out = append(out, w)
		}
		x := &out[len(out)-1]
		x.Parts = append(x.Parts, p)
		x.Size += p.Size
	}
	return out, rows.Err()
}

// Playable gives the path and type of what the player should get for a part.
func (l *Library) Playable(ctx context.Context, part string) (path, mime string, err error) {
	var file, play, name string
	if err := l.DB.QueryRowContext(ctx, `SELECT p.file, p.play, p.name FROM parts p JOIN works w ON w.id = p.work WHERE p.id = ?`, part).Scan(&file, &play, &name); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", "", os.ErrNotExist
		}
		return "", "", err
	}
	if play != "" {
		return l.at("files", file[:2], play), mimeOf(play), nil
	}
	return l.File(file), mimeOf(name), nil
}

func mimeOf(name string) string {
	switch extOf(name) {
	case "mp4", "m4v", "mov":
		return "video/mp4"
	case "mp3":
		return "audio/mpeg"
	case "m4a", "aac":
		return "audio/mp4"
	case "flac":
		return "audio/flac"
	case "webm", "mkv":
		return "video/webm"
	case "ogg", "oga", "opus":
		return "audio/ogg"
	}
	return "application/octet-stream"
}

// Remove puts a work in the bin for 30 days. Restore takes it out again.
func (l *Library) Remove(ctx context.Context, id string) error {
	return l.mark(ctx, id, time.Now().Unix())
}
func (l *Library) Restore(ctx context.Context, id string) error { return l.mark(ctx, id, 0) }
func (l *Library) mark(ctx context.Context, id string, gone int64) error {
	r, err := l.DB.ExecContext(ctx, `UPDATE works SET gone = ? WHERE id = ?`, gone, id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return os.ErrNotExist
	}
	return nil
}

const Bin = 30 * 24 * time.Hour

// Empty deletes for good what the owner removed more than 30 days ago. Nothing else in here deletes a file.
func (l *Library) Empty(ctx context.Context, now time.Time) error {
	rows, err := l.DB.QueryContext(ctx, `SELECT id FROM works WHERE gone > 0 AND gone < ?`, now.Add(-Bin).Unix())
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		if _, err := l.DB.ExecContext(ctx, `DELETE FROM works WHERE id = ?`, id); err != nil {
			return err
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err = l.DB.QueryContext(ctx, `SELECT sha FROM files WHERE sha NOT IN (SELECT file FROM parts)`)
	if err != nil {
		return err
	}
	var files []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			return err
		}
		files = append(files, s)
	}
	rows.Close()
	for _, s := range files {
		for _, p := range []string{l.File(s), l.File(s) + ".play.mp4", l.File(s) + ".play.m4a"} {
			os.Remove(p)
		}
		if _, err := l.DB.ExecContext(ctx, `DELETE FROM files WHERE sha = ?`, s); err != nil {
			return err
		}
	}
	return nil
}

// Check reads a few of the oldest-checked files again and marks the damaged ones.
func (l *Library) Check(ctx context.Context, most int64) (bad []string, err error) {
	rows, err := l.DB.QueryContext(ctx, `SELECT sha, size FROM files ORDER BY checked LIMIT 200`)
	if err != nil {
		return nil, err
	}
	type file struct {
		sha  string
		size int64
	}
	var list []file
	for rows.Next() {
		var f file
		if err := rows.Scan(&f.sha, &f.size); err != nil {
			rows.Close()
			return nil, err
		}
		list = append(list, f)
	}
	rows.Close()
	for _, f := range list {
		if most -= f.size; most < 0 || ctx.Err() != nil {
			break
		}
		sha, _, err := hashFile(l.File(f.sha))
		broken := err != nil || sha != f.sha
		if broken {
			bad = append(bad, f.sha)
		}
		if _, err := l.DB.ExecContext(ctx, `UPDATE files SET checked = ?, bad = ? WHERE sha = ?`, time.Now().Unix(), broken, f.sha); err != nil {
			return bad, err
		}
	}
	return bad, nil
}

// Known moves the files that are here already to the list of what's left out.
func (l *Library) Known(ctx context.Context, s *Sorted) {
	have := map[string]bool{}
	mark := func(name string, size int64) string { return fmt.Sprintf("%s|%d", filepath.Base(name), size) }
	if rows, err := l.DB.QueryContext(ctx, `SELECT p.name, f.size FROM parts p JOIN files f ON f.sha = p.file JOIN works w ON w.id = p.work WHERE w.gone = 0`); err == nil {
		for rows.Next() {
			var n string
			var z int64
			if rows.Scan(&n, &z) == nil {
				have[mark(n, z)] = true
			}
		}
		rows.Close()
	}
	docs := map[string]bool{}
	_ = l.Vault.With(func(db *sql.DB) error {
		rows, err := db.QueryContext(ctx, `SELECT name, size FROM docs WHERE gone = 0 AND kind <> 'chat'`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var n string
			var z int64
			if rows.Scan(&n, &z) == nil {
				docs[mark(n, z)] = true
			}
		}
		return rows.Err()
	})
	works := s.Works[:0]
	for _, w := range s.Works {
		parts := w.Parts[:0:0]
		for _, p := range w.Parts {
			if have[mark(p.File.Path, p.File.Size)] {
				s.Left = append(s.Left, Left{p.File, "Already here"})
				w.Size -= p.File.Size
				continue
			}
			parts = append(parts, p)
		}
		if w.Parts = parts; len(parts) > 0 {
			works = append(works, w)
		}
	}
	s.Works = works
	list := s.Docs[:0]
	for _, d := range s.Docs {
		if docs[mark(d.File.Path, d.File.Size)] {
			s.Left = append(s.Left, Left{d.File, "Already here"})
			continue
		}
		list = append(list, d)
	}
	s.Docs = list
}

func tookIn(n int, one, more string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + more
}

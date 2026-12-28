package hub

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/safehttp"
	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

// The hub keeps its own copy of two things that came in: videos from Reddit and podcast episodes.
// They play from here then, also when the place they came from is slow or gone. Only the owner gets them.

const (
	copyTries  = 3
	longCopy   = 700 << 20 // the biggest episode worth keeping
	clipLength = 20 * time.Minute
	copySpace  = 20e9 // always left free for everything else
)

// quiet is when big files are fetched: after the internet comes back and before anyone is up.
func quiet(t time.Time) bool {
	m := t.Hour()*60 + t.Minute()
	return m >= 3*60+30 && m < 8*60
}

// worthCopy picks what gets a copy. Episodes only come in the quiet hours.
const worthCopy = `fit = 1 AND copy = '' AND copy_tries < ? AND src LIKE 'https://%' AND (net = 'Reddit' AND kind = 'post' OR kind = 'podcast' AND ?)`

// RunCopies fetches copies one at a time until ctx ends.
func (h *Hub) RunCopies(ctx context.Context) {
	if h.Copies == "" {
		return
	}
	for {
		wait := time.Minute
		if h.nextCopy(ctx) {
			wait = 2 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// nextCopy fetches one, and says whether there was one to fetch.
func (h *Hub) nextCopy(ctx context.Context) bool {
	l, err := h.DB.Items(ctx, `WHERE `+worthCopy+` ORDER BY copy_tries, kind = 'podcast', date DESC LIMIT 1`, copyTries, quiet(time.Now()))
	if err != nil || len(l) == 0 || !h.online(ctx) {
		return false
	}
	i := l[0]
	if !h.roomForCopy(ctx) {
		return false
	}
	name, size, err := h.fetchCopy(ctx, i)
	if err != nil {
		if ctx.Err() != nil {
			return false
		}
		h.Log.Info("no copy", "title", i.Title, "err", err)
		_, _ = h.DB.ExecContext(ctx, `UPDATE items SET copy_tries = copy_tries + 1 WHERE id = ?`, i.ID)
		return true
	}
	if _, err := h.DB.ExecContext(ctx, `UPDATE items SET copy = ?, copy_size = ?, copy_at = ? WHERE id = ?`, name, size, time.Now().Unix(), i.ID); err != nil {
		os.Remove(filepath.Join(h.Copies, name))
		return false
	}
	h.Log.Info("copied", "title", i.Title, "mb", size>>20)
	return true
}

func (h *Hub) online(ctx context.Context) bool {
	return h.Fetch == nil || h.Fetch.Online == nil || h.Fetch.Online(ctx)
}

func (h *Hub) fetchCopy(ctx context.Context, i store.Item) (string, int64, error) {
	if err := os.MkdirAll(h.Copies, 0o700); err != nil {
		return "", 0, err
	}
	part := filepath.Join(h.Copies, i.ID+".part")
	defer os.Remove(part)
	ext, err := "", error(nil)
	if i.Kind == "podcast" {
		ext, err = h.episode(ctx, i.Src, part)
	} else {
		ext, err = h.clip(ctx, i.Src, part)
	}
	if err != nil {
		return "", 0, err
	}
	st, err := os.Stat(part)
	if err != nil {
		return "", 0, err
	}
	if st.Size() < 10<<10 {
		return "", 0, errors.New("almost nothing came")
	}
	name := i.ID + ext
	return name, st.Size(), os.Rename(part, filepath.Join(h.Copies, name))
}

var sounds = map[string]string{"audio/mpeg": ".mp3", "audio/mp3": ".mp3", "audio/mp4": ".m4a", "audio/x-m4a": ".m4a", "audio/m4a": ".m4a", "audio/aac": ".aac", "audio/ogg": ".ogg", "audio/opus": ".ogg"}

func (h *Hub) episode(ctx context.Context, src, to string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", safehttp.Agent)
	c := *safehttp.Client
	c.Timeout = 0
	res, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", safehttp.StatusError(res.StatusCode)
	}
	kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	ext := sounds[kind]
	if ext == "" {
		return "", fmt.Errorf("it's %q, and not a sound this knows", kind)
	}
	if res.ContentLength > longCopy {
		return "", errors.New("it's too big")
	}
	f, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(f, io.LimitReader(res.Body, longCopy+1))
	if e := f.Close(); err == nil {
		err = e
	}
	switch {
	case err != nil:
		return "", err
	case n > longCopy:
		return "", errors.New("it's too big")
	case res.ContentLength > 0 && n != res.ContentLength:
		return "", errors.New("it broke off")
	}
	return ext, nil
}

// clip puts the pieces of a video from Reddit together. ffmpeg opens the addresses itself,
// so it only ever gets one on Reddit's own video host.
func (h *Hub) clip(ctx context.Context, src, to string) (string, error) {
	u, err := url.Parse(src)
	if err != nil || u.Scheme != "https" || u.Host != "v.redd.it" || u.User != nil {
		return "", errors.New("it isn't a video on Reddit")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	c := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-loglevel", "error", "-y", "-protocol_whitelist", "https,tls,tcp,crypto", "-i", u.String(),
		"-t", fmt.Sprint(int(clipLength.Seconds())), "-fs", "400M", "-c", "copy", "-movflags", "+faststart", "-f", "mp4", to)
	c.WaitDelay = 5 * time.Second
	if b, err := c.CombinedOutput(); err != nil {
		line, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
		return "", fmt.Errorf("ffmpeg: %w %s", err, line)
	}
	return ".mp4", nil
}

// roomForCopy makes sure the copies stay below their limit. The oldest go first, and never one
// the owner liked, saved or wrote on. While the vault is locked nobody knows which those are.
func (h *Hub) roomForCopy(ctx context.Context) bool {
	var used int64
	if err := h.DB.QueryRowContext(ctx, `SELECT coalesce(sum(copy_size), 0) FROM items WHERE copy <> ''`).Scan(&used); err != nil {
		return false
	}
	over := used - h.CopiesMost
	if h.Lib != nil {
		over = max(over, copySpace-h.Lib.Free())
	}
	if over < 0 {
		return true
	}
	dear, err := h.dear(ctx, false)
	if err != nil {
		return false
	}
	return h.dropCopies(ctx, dear, over+longCopy, `1 = 1`) > over
}

// dear lists what the owner wrote on, liked or saved, and with opened set also what they only opened.
func (h *Hub) dear(ctx context.Context, opened bool) (map[string]bool, error) {
	keep := map[string]bool{}
	err := h.Vault.With(func(db *sql.DB) error {
		rows, err := db.QueryContext(ctx, `SELECT item FROM marks WHERE ? OR what IN ('up', 'save') UNION SELECT item FROM notes UNION SELECT ps.item FROM playlist_songs ps JOIN playlists p ON p.id = ps.list WHERE p.gone = 0`, opened)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			keep[id] = true
		}
		return rows.Err()
	})
	return keep, err
}

// dropCopies lets go of copies, oldest first, until enough bytes are free. It gives how many are.
func (h *Hub) dropCopies(ctx context.Context, dear map[string]bool, enough int64, where string) (freed int64) {
	rows, err := h.DB.QueryContext(ctx, `SELECT id, copy, copy_size FROM items WHERE copy <> '' AND kept = 0 AND `+where+` ORDER BY copy_at`)
	if err != nil {
		return 0
	}
	type one struct {
		id, name string
		size     int64
	}
	var l []one
	for rows.Next() {
		var x one
		if rows.Scan(&x.id, &x.name, &x.size) == nil && !dear[x.id] {
			l = append(l, x)
		}
	}
	rows.Close()
	for _, x := range l {
		if freed >= enough {
			break
		}
		// Three tries is what says it isn't fetched again.
		if _, err := h.DB.ExecContext(ctx, `UPDATE items SET copy = '', copy_size = 0, copy_tries = ? WHERE id = ?`, copyTries, x.id); err != nil {
			return freed
		}
		os.Remove(filepath.Join(h.Copies, filepath.Base(x.name)))
		freed += x.size
	}
	return freed
}

// tidyCopies is the nightly part: copies of posts that left the feed go, and so do files nothing points at.
func (h *Hub) tidyCopies(ctx context.Context) error {
	if h.Copies == "" {
		return nil
	}
	if dear, err := h.dear(ctx, false); err == nil {
		h.dropCopies(ctx, dear, 1<<62, fmt.Sprintf(`fit = 0 AND copy_at < %d`, time.Now().AddDate(0, 0, -3).Unix()))
	}
	l, err := os.ReadDir(h.Copies)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	for _, f := range l {
		var n int
		if h.DB.QueryRowContext(ctx, `SELECT count(*) FROM items WHERE copy = ?`, f.Name()).Scan(&n) == nil && n == 0 && !strings.HasSuffix(f.Name(), ".part") {
			os.Remove(filepath.Join(h.Copies, f.Name()))
		}
	}
	return err
}

func (h *Hub) copyRoutes(on route2) {
	on("GET /copy/{id}", func(w http.ResponseWriter, r *http.Request) error {
		i, err := h.DB.Item(r.Context(), r.PathValue("id"))
		if err != nil || i.Copy == "" || h.Copies == "" {
			return os.ErrNotExist
		}
		f, err := os.Open(filepath.Join(h.Copies, filepath.Base(i.Copy)))
		if err != nil {
			return err
		}
		defer f.Close()
		kind := "video/mp4"
		for k, ext := range sounds {
			if ext == filepath.Ext(i.Copy) && k != "audio/mp3" && k != "audio/x-m4a" && k != "audio/m4a" && k != "audio/opus" {
				kind = k
			}
		}
		w.Header().Set("Content-Type", kind)
		w.Header().Set("Cache-Control", "private, max-age=86400")
		http.ServeContent(w, r, "", time.Time{}, f)
		return nil
	})
}

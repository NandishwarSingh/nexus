package hub

import (
	"compress/gzip"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/NandishwarSingh/nexus/hub/internal/vault"
)

// Study mode shows posts and questions about what the owner is studying. What somebody studies says
// a lot about who and where they are, so none of it is in this repository: the posts, their drawings and
// pictures are files in a folder beside the sources. They're read whenever they're asked for, so new ones
// need no restart. Visitors have no such folder and no such requests. See web/src/study/data.ts for the shape.

const (
	studyPosts    = "posts.json"
	studyDrawings = "drawings.js"
	studyMost     = 8 << 20
)

var studyNames = regexp.MustCompile(`^[\w-]{1,64}\.(js|jpg)$`)

// studyFile reads one of the files. A missing one is the ordinary case of somebody who isn't studying.
func (h *Hub) studyFile(name string) ([]byte, error) {
	if h.Study == "" || h.Guest {
		return nil, os.ErrNotExist
	}
	p := filepath.Join(h.Study, name)
	st, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if st.Size() > studyMost {
		return nil, fmt.Errorf("%s is too big", name)
	}
	return os.ReadFile(p)
}

func (h *Hub) studies() bool {
	_, err := h.studyFile(studyPosts)
	return err == nil
}

type studyMark struct {
	State  string `json:"state,omitempty"`
	Misses int    `json:"misses,omitempty"`
	At     string `json:"at,omitempty"`
	Saved  bool   `json:"saved,omitempty"`
}

func studyMarks(db *sql.DB) (map[string]studyMark, error) {
	rows, err := db.Query(`SELECT post, state, misses, at, saved FROM study`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]studyMark{}
	for rows.Next() {
		var id string
		var at int64
		var m studyMark
		if err := rows.Scan(&id, &m.State, &m.Misses, &at, &m.Saved); err != nil {
			return nil, err
		}
		if at > 0 {
			m.At = time.Unix(at, 0).UTC().Format(time.RFC3339)
		}
		out[id] = m
	}
	return out, rows.Err()
}

func (h *Hub) studyRoutes(on route2) {
	on("GET /api/study", func(w http.ResponseWriter, r *http.Request) error {
		b, err := h.studyFile(studyPosts)
		if err != nil {
			return err
		}
		if !json.Valid(b) {
			return errors.New("the study posts can't be read")
		}
		drawings := ""
		if d, err := h.studyFile(studyDrawings); err == nil {
			sum := sha256.Sum256(d)
			drawings = "/study/" + studyDrawings + "?v=" + hex.EncodeToString(sum[:6])
		}
		marks := map[string]studyMark{}
		err = h.Vault.With(func(db *sql.DB) (err error) { marks, err = studyMarks(db); return err })
		if err != nil && !errors.Is(err, vault.ErrLocked) {
			return err
		}
		return reply(w, map[string]any{"posts": json.RawMessage(b), "drawings": drawings, "marks": marks})
	})
	on("PUT /api/study/{post}", func(w http.ResponseWriter, r *http.Request) error {
		id := r.PathValue("post")
		var b struct {
			State string
			Saved *bool
		}
		if err := read(w, r, &b); err != nil {
			return err
		}
		if len(id) > 80 || (b.State == "") == (b.Saved == nil) || !slices.Contains([]string{"", "right", "wrong", "read"}, b.State) {
			return bad("say right, wrong or read, or whether it's saved")
		}
		return h.done(w, func(db *sql.DB) error {
			if b.Saved != nil {
				_, err := db.Exec(`INSERT INTO study (post, saved) VALUES (?, ?) ON CONFLICT (post) DO UPDATE SET saved = excluded.saved`, id, *b.Saved)
				return err
			}
			_, err := db.Exec(`INSERT INTO study (post, state, at, misses) VALUES (?1, ?2, unixepoch(), ?2 = 'wrong')
				ON CONFLICT (post) DO UPDATE SET state = excluded.state, at = excluded.at, misses = misses + excluded.misses`, id, b.State)
			return err
		})
	})
	// The app loads the drawings as a script and the pictures as pictures, so this address isn't under /api.
	on("GET /study/{file}", func(w http.ResponseWriter, r *http.Request) error {
		name := r.PathValue("file")
		if !studyNames.MatchString(name) {
			return os.ErrNotExist
		}
		b, err := h.studyFile(name)
		if err != nil {
			return err
		}
		if strings.HasSuffix(name, ".jpg") {
			w.Header().Set("Content-Type", "image/jpeg")
			w.Header().Set("Cache-Control", "private, max-age=604800")
			_, _ = w.Write(b)
			return nil
		}
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
		if unpacks(r) {
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Vary", "Accept-Encoding")
			b = pack(b, gzip.BestCompression)
		}
		_, _ = w.Write(b)
		return nil
	})
}

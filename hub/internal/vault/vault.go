// Package vault keeps the personal half: an encrypted database and encrypted files.
//
// One random secret opens everything. The secret itself is only stored wrapped,
// once for each way in: the master password, and later the board. Files are
// written to a public key, so new ones can arrive while the vault is locked.
package vault

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"filippo.io/age"
	_ "github.com/ncruces/go-sqlite3/driver"
	_ "github.com/ncruces/go-sqlite3/vfs/adiantum"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"

	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

//go:embed migrations/*.sql
var migrations embed.FS

var (
	ErrLocked = errors.New("the vault is locked")
	ErrWrong  = errors.New("that isn't the password")
	ErrShort  = errors.New("use at least 8 characters")
	ErrSet    = errors.New("there is a master password already, change it instead")
)

// Argon2id settings. One guess took 544 ms and 256 MB on the hub.
const (
	argonTime   = 6
	argonMemory = 256 * 1024
	argonLanes  = 4
)

type wrap struct {
	Kind   string `json:"kind"` // "setup", "password" or "board"
	Salt   []byte `json:"salt,omitempty"`
	Time   uint32 `json:"time,omitempty"`
	Memory uint32 `json:"memory,omitempty"`
	Lanes  uint8  `json:"lanes,omitempty"`
	// Board: what the board needs to give the same key again.
	Capsule []byte `json:"capsule,omitempty"`
	Nonce   []byte `json:"nonce"`
	Box     []byte `json:"box"`
}

type header struct {
	Version   int    `json:"version"`
	Name      string `json:"name"` // the database file, which changes when the key does
	Recipient string `json:"recipient"`
	Wraps     []wrap `json:"wraps"`
}

type secret struct {
	DB       []byte `json:"db"`
	Identity string `json:"identity"`
}

type Vault struct {
	dir string

	mu     sync.RWMutex
	head   header
	secret *secret
	db     *sql.DB
	id     *age.HybridIdentity
	since  time.Time
	watch  []func(open bool)
}

// Load reads the vault in dir. A new one gets a setup key next to it, so the hub
// is useful before the owner has chosen a password. Setting one removes that key.
func Load(ctx context.Context, dir string) (*Vault, error) {
	if err := os.MkdirAll(filepath.Join(dir, "files"), 0o700); err != nil {
		return nil, err
	}
	v := &Vault{dir: dir}
	b, err := os.ReadFile(v.path("vault.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return v, v.create(ctx)
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &v.head); err != nil {
		return nil, fmt.Errorf("vault.json: %w", err)
	}
	if k, err := os.ReadFile(v.path("setup.key")); err == nil {
		if err := v.openWith(ctx, "setup", func(wrap) ([]byte, error) { return k, nil }); err != nil {
			return nil, fmt.Errorf("setup key: %w", err)
		}
	}
	return v, nil
}

func (v *Vault) path(name string) string { return filepath.Join(v.dir, name) }

func random(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}

func seal(key []byte, kind string, s *secret) (wrap, error) {
	a, err := chacha20poly1305.NewX(key)
	if err != nil {
		return wrap{}, err
	}
	plain, err := json.Marshal(s)
	if err != nil {
		return wrap{}, err
	}
	n := random(a.NonceSize())
	return wrap{Kind: kind, Nonce: n, Box: a.Seal(nil, n, plain, []byte("nexus vault "+kind))}, nil
}

func unseal(key []byte, w wrap) (*secret, error) {
	a, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	if len(w.Nonce) != a.NonceSize() {
		return nil, ErrWrong
	}
	plain, err := a.Open(nil, w.Nonce, w.Box, []byte("nexus vault "+w.Kind))
	if err != nil {
		return nil, ErrWrong
	}
	var s secret
	if err := json.Unmarshal(plain, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func (v *Vault) create(ctx context.Context) error {
	id, err := age.GenerateHybridIdentity()
	if err != nil {
		return err
	}
	s := &secret{DB: random(32), Identity: id.String()}
	key := random(32)
	w, err := seal(key, "setup", s)
	if err != nil {
		return err
	}
	if err := writeFile(v.path("setup.key"), key); err != nil {
		return err
	}
	v.head = header{Version: 1, Name: "personal-" + hex.EncodeToString(random(4)) + ".db", Recipient: id.Recipient().String(), Wraps: []wrap{w}}
	if err := v.save(); err != nil {
		return err
	}
	return v.open(ctx, s)
}

// writeFile replaces a file in one go, so a power cut leaves the old one or the new one.
func writeFile(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".new-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (v *Vault) save() error {
	b, err := json.MarshalIndent(v.head, "", " ")
	if err != nil {
		return err
	}
	return writeFile(v.path("vault.json"), b)
}

func openDB(ctx context.Context, path string, key []byte) (*sql.DB, error) {
	db, err := sql.Open("sqlite3", "file:"+path+"?vfs=adiantum&_pragma=hexkey('"+hex.EncodeToString(key)+"')&_pragma=temp_store(memory)&_pragma=busy_timeout(8000)&_pragma=foreign_keys(1)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	sub, err := fs.Sub(migrations, "migrations")
	if err == nil {
		err = store.Migrate(ctx, db, sub)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func (v *Vault) open(ctx context.Context, s *secret) error {
	id, err := age.ParseHybridIdentity(s.Identity)
	if err != nil {
		return err
	}
	db, err := openDB(ctx, v.path(v.head.Name), s.DB)
	if err != nil {
		return err
	}
	v.secret, v.id, v.db, v.since = s, id, db, time.Now()
	return nil
}

func (v *Vault) openWith(ctx context.Context, kind string, key func(wrap) ([]byte, error)) error {
	v.mu.Lock()
	if v.db != nil && kind != "password" {
		v.mu.Unlock()
		return nil
	}
	err := ErrWrong
	for _, w := range v.head.Wraps {
		if w.Kind != kind {
			continue
		}
		var k []byte
		if k, err = key(w); err != nil {
			continue
		}
		var s *secret
		if s, err = unseal(k, w); err != nil {
			continue
		}
		if v.db == nil {
			err = v.open(ctx, s)
		}
		break
	}
	open := v.db != nil && err == nil
	v.mu.Unlock()
	if open {
		v.tell(true)
	}
	return err
}

func slow(password string, w wrap) []byte {
	return argon2.IDKey([]byte(password), w.Salt, w.Time, w.Memory, w.Lanes, chacha20poly1305.KeySize)
}

var guess sync.Mutex // one guess at a time: each needs 256 MB

// Unlock opens the vault with the master password.
func (v *Vault) Unlock(ctx context.Context, password string) error {
	guess.Lock()
	defer guess.Unlock()
	return v.openWith(ctx, "password", func(w wrap) ([]byte, error) { return slow(password, w), nil })
}

// SetPassword sets the first master password. Until then the key lay beside the
// data, so the database moves to a new key and the old file and key are removed.
func (v *Vault) SetPassword(ctx context.Context, password string) error {
	if len([]rune(password)) < 8 {
		return ErrShort
	}
	guess.Lock()
	defer guess.Unlock()
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.has("password") {
		return ErrSet
	}
	if v.db == nil {
		return ErrLocked
	}
	fresh := &secret{DB: random(32), Identity: v.secret.Identity}
	name := "personal-" + hex.EncodeToString(random(4)) + ".db"
	uri := "file:" + v.path(name) + "?vfs=adiantum&hexkey=" + hex.EncodeToString(fresh.DB)
	if _, err := v.db.ExecContext(ctx, `VACUUM INTO ?`, uri); err != nil {
		return fmt.Errorf("moving to a new key: %w", err)
	}
	next, err := openDB(ctx, v.path(name), fresh.DB)
	if err != nil {
		return err
	}
	w, err := v.passwordWrap(password, fresh)
	if err != nil {
		next.Close()
		return err
	}
	old, oldName, oldHead := v.db, v.head.Name, v.head
	v.head.Name, v.head.Wraps = name, []wrap{w}
	if err := v.save(); err != nil {
		v.head = oldHead
		next.Close()
		return err
	}
	v.db, v.secret = next, fresh
	old.Close()
	for _, f := range []string{oldName, oldName + "-journal", oldName + "-wal", "setup.key"} {
		_ = os.Remove(v.path(f))
	}
	return nil
}

func (v *Vault) passwordWrap(password string, s *secret) (wrap, error) {
	p := wrap{Salt: random(16), Time: argonTime, Memory: argonMemory, Lanes: argonLanes}
	w, err := seal(slow(password, p), "password", s)
	w.Salt, w.Time, w.Memory, w.Lanes = p.Salt, p.Time, p.Memory, p.Lanes
	return w, err
}

// ChangePassword swaps the password. Files and the database keep their keys.
func (v *Vault) ChangePassword(ctx context.Context, old, next string) error {
	if len([]rune(next)) < 8 {
		return ErrShort
	}
	guess.Lock()
	defer guess.Unlock()
	v.mu.Lock()
	defer v.mu.Unlock()
	for k, w := range v.head.Wraps {
		if w.Kind != "password" {
			continue
		}
		s, err := unseal(slow(old, w), w)
		if err != nil {
			return err
		}
		n, err := v.passwordWrap(next, s)
		if err != nil {
			return err
		}
		v.head.Wraps[k] = n
		if err := v.save(); err != nil {
			v.head.Wraps[k] = w
			return err
		}
		return nil
	}
	return ErrWrong
}

// AddBoard adds the board as a second way in. key is what the board gives back for capsule.
func (v *Vault) AddBoard(capsule, key []byte) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.secret == nil {
		return ErrLocked
	}
	w, err := seal(key, "board", v.secret)
	if err != nil {
		return err
	}
	w.Capsule = capsule
	return v.setBoard(&w)
}

// DropBoard makes the board useless for this vault. The password still opens it.
func (v *Vault) DropBoard() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.secret == nil {
		return ErrLocked
	}
	if !v.has("password") {
		return errors.New("choose a master password first")
	}
	return v.setBoard(nil)
}

func (v *Vault) setBoard(w *wrap) error {
	old := v.head.Wraps
	keep := old[:0:0]
	for _, x := range old {
		if x.Kind != "board" {
			keep = append(keep, x)
		}
	}
	if w != nil {
		keep = append(keep, *w)
	}
	v.head.Wraps = keep
	if err := v.save(); err != nil {
		v.head.Wraps = old
		return err
	}
	return nil
}

// UnlockBoard opens the vault with whatever answers for the board.
func (v *Vault) UnlockBoard(ctx context.Context, answer func(capsule []byte) ([]byte, error)) error {
	return v.openWith(ctx, "board", func(w wrap) ([]byte, error) { return answer(w.Capsule) })
}

func (v *Vault) has(kind string) bool {
	for _, w := range v.head.Wraps {
		if w.Kind == kind {
			return true
		}
	}
	return false
}

// Lock drops every key from memory. Without a password or board there would be no way back in.
func (v *Vault) Lock() error {
	v.mu.Lock()
	if !v.has("password") && !v.has("board") {
		v.mu.Unlock()
		return errors.New("choose a master password first")
	}
	if v.db == nil {
		v.mu.Unlock()
		return nil
	}
	err := v.db.Close()
	subtle.ConstantTimeCopy(1, v.secret.DB, make([]byte, len(v.secret.DB)))
	v.db, v.secret, v.id = nil, nil, nil
	v.mu.Unlock()
	v.tell(false)
	return err
}

type State struct {
	Open     bool `json:"open"`
	Password bool `json:"password"`
	Board    bool `json:"board"`
}

func (v *Vault) State() State {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return State{Open: v.db != nil, Password: v.has("password"), Board: v.has("board")}
}

// OnChange calls f after the vault opens or locks.
func (v *Vault) OnChange(f func(open bool)) { v.mu.Lock(); v.watch = append(v.watch, f); v.mu.Unlock() }

func (v *Vault) tell(open bool) {
	v.mu.RLock()
	w := v.watch
	v.mu.RUnlock()
	for _, f := range w {
		go f(open)
	}
}

// With runs f with the personal database while it can't be locked away underneath.
func (v *Vault) With(f func(db *sql.DB) error) error {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.db == nil {
		return ErrLocked
	}
	return f(v.db)
}

/* ----------------------------------------------------------------- files -- */

// Seal encrypts r into a new file and gives its name. It works while locked.
func (v *Vault) Seal(r io.Reader) (string, error) {
	v.mu.RLock()
	to, err := age.ParseHybridRecipient(v.head.Recipient)
	v.mu.RUnlock()
	if err != nil {
		return "", err
	}
	name := base64.RawURLEncoding.EncodeToString(random(15)) + ".age"
	f, err := os.OpenFile(v.path("files/"+name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	fail := func(err error) (string, error) { f.Close(); os.Remove(f.Name()); return "", err }
	w, err := age.Encrypt(f, to)
	if err != nil {
		return fail(err)
	}
	if _, err := io.Copy(w, r); err != nil {
		return fail(err)
	}
	if err := w.Close(); err != nil {
		return fail(err)
	}
	if err := f.Sync(); err != nil {
		return fail(err)
	}
	return name, f.Close()
}

// Opened is one of the files, decrypted as it's read. It can jump, so videos and big PDFs work.
type Opened struct {
	*io.SectionReader
	f *os.File
}

func (o *Opened) Close() error { return o.f.Close() }

// Unseal opens one of the files.
func (v *Vault) Unseal(name string) (*Opened, error) {
	v.mu.RLock()
	id := v.id
	v.mu.RUnlock()
	if id == nil {
		return nil, ErrLocked
	}
	f, err := os.Open(v.path("files/" + filepath.Base(name)))
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err == nil {
		var r io.ReaderAt
		var n int64
		if r, n, err = age.DecryptReaderAt(f, st.Size(), id); err == nil {
			return &Opened{io.NewSectionReader(r, 0, n), f}, nil
		}
	}
	f.Close()
	return nil, err
}

func (v *Vault) Remove(name string) error { return os.Remove(v.path("files/" + filepath.Base(name))) }

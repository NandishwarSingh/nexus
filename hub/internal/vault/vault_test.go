package vault

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

const phrase = "the blue kettle sings at noon"

func fresh(t *testing.T) (*Vault, string) {
	t.Helper()
	dir := t.TempDir()
	v, err := Load(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return v, dir
}

func note(t *testing.T, v *Vault, text string) {
	t.Helper()
	if err := v.With(func(db *sql.DB) error {
		_, err := db.Exec(`INSERT INTO notes (item, who, text, at) VALUES ('x', 'you', ?, 1)`, text)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func notes(v *Vault) (n int, err error) {
	err = v.With(func(db *sql.DB) error { return db.QueryRow(`SELECT count(*) FROM notes`).Scan(&n) })
	return
}

func reload(t *testing.T, dir string) *Vault {
	t.Helper()
	v, err := Load(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestPasswordOpensAndLocks(t *testing.T) {
	v, dir := fresh(t)
	note(t, v, phrase)
	if err := v.Lock(); err == nil {
		t.Fatal("locked with no way back in")
	}
	if err := v.SetPassword(t.Context(), "short"); !errors.Is(err, ErrShort) {
		t.Fatalf("short password: %v", err)
	}
	if err := v.SetPassword(t.Context(), "correct horse"); err != nil {
		t.Fatal(err)
	}
	if n, err := notes(v); n != 1 || err != nil {
		t.Fatalf("after setting a password: %d notes, %v", n, err)
	}
	if err := v.SetPassword(t.Context(), "another one"); !errors.Is(err, ErrSet) {
		t.Fatalf("a second first password: %v", err)
	}
	if err := v.Lock(); err != nil {
		t.Fatal(err)
	}
	if _, err := notes(v); !errors.Is(err, ErrLocked) {
		t.Fatalf("read while locked: %v", err)
	}
	if err := v.Unlock(t.Context(), "wrong horse"); !errors.Is(err, ErrWrong) {
		t.Fatalf("wrong password: %v", err)
	}
	if v.State().Open {
		t.Fatal("a wrong password opened it")
	}
	// A restart has to ask again.
	if _, err := os.Stat(filepath.Join(dir, "setup.key")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the setup key is still there")
	}
	v = reload(t, dir)
	if v.State().Open {
		t.Fatal("open after a restart without the password")
	}
	if err := v.Unlock(t.Context(), "correct horse"); err != nil {
		t.Fatal(err)
	}
	if n, _ := notes(v); n != 1 {
		t.Fatal("the note is gone")
	}
}

func TestChangePassword(t *testing.T) {
	v, dir := fresh(t)
	if err := v.SetPassword(t.Context(), "first password"); err != nil {
		t.Fatal(err)
	}
	if err := v.ChangePassword(t.Context(), "not it at all", "second password"); !errors.Is(err, ErrWrong) {
		t.Fatalf("changed with a wrong password: %v", err)
	}
	if err := v.ChangePassword(t.Context(), "first password", "second password"); err != nil {
		t.Fatal(err)
	}
	v = reload(t, dir)
	if err := v.Unlock(t.Context(), "first password"); !errors.Is(err, ErrWrong) {
		t.Fatalf("the old password still works: %v", err)
	}
	if err := v.Unlock(t.Context(), "second password"); err != nil {
		t.Fatal(err)
	}
}

func TestNothingReadableOnDisk(t *testing.T) {
	v, dir := fresh(t)
	note(t, v, phrase)
	name, err := v.Seal(bytes.NewReader([]byte(phrase)))
	if err != nil {
		t.Fatal(err)
	}
	if err := v.SetPassword(t.Context(), "correct horse"); err != nil {
		t.Fatal(err)
	}
	note(t, v, phrase)
	files := 0
	_ = filepath.Walk(dir, func(p string, i os.FileInfo, err error) error {
		if err != nil || i.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		files++
		if bytes.Contains(b, []byte("kettle")) || bytes.Contains(b, []byte("SQLite format")) || bytes.Contains(b, []byte("correct horse")) {
			t.Errorf("%s can be read without the key", filepath.Base(p))
		}
		return nil
	})
	if files < 3 {
		t.Fatalf("only looked at %d files", files)
	}
	r, err := v.Unseal(name)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if b, _ := io.ReadAll(r); string(b) != phrase {
		t.Fatalf("got %q back", b)
	}
}

func TestSealWhileLockedAndTampering(t *testing.T) {
	v, dir := fresh(t)
	if err := v.SetPassword(t.Context(), "correct horse"); err != nil {
		t.Fatal(err)
	}
	if err := v.Lock(); err != nil {
		t.Fatal(err)
	}
	big := bytes.Repeat([]byte("0123456789abcdef"), 16<<10)
	name, err := v.Seal(bytes.NewReader(big))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Unseal(name); !errors.Is(err, ErrLocked) {
		t.Fatalf("opened a file while locked: %v", err)
	}
	if err := v.Unlock(t.Context(), "correct horse"); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "files", name)
	good, _ := os.ReadFile(p)
	flip := bytes.Clone(good)
	flip[len(flip)/2] ^= 1
	for what, b := range map[string][]byte{"changed": flip, "cut off": good[:len(good)-70000], "without its last byte": good[:len(good)-1]} {
		os.WriteFile(p, b, 0o600)
		r, err := v.Unseal(name)
		if err == nil {
			_, err = io.ReadAll(r)
			r.Close()
		}
		if err == nil {
			t.Errorf("a file that was %s still opened", what)
		}
	}
}

func TestBoard(t *testing.T) {
	v, dir := fresh(t)
	if err := v.SetPassword(t.Context(), "correct horse"); err != nil {
		t.Fatal(err)
	}
	key := random(32)
	if err := v.AddBoard([]byte("capsule"), key); err != nil {
		t.Fatal(err)
	}
	v = reload(t, dir)
	if err := v.UnlockBoard(t.Context(), func([]byte) ([]byte, error) { return random(32), nil }); err == nil || v.State().Open {
		t.Fatal("another board opened it")
	}
	if err := v.UnlockBoard(t.Context(), func(c []byte) ([]byte, error) {
		if string(c) != "capsule" {
			t.Fatalf("asked with %q", c)
		}
		return key, nil
	}); err != nil {
		t.Fatal(err)
	}
}

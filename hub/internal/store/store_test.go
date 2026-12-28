package store

import (
	"context"
	"database/sql"
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
)

func TestMigrationsGoUpAndBack(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	dir, err := fs.Sub(migrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(database.DialectSQLite3, d.DB, dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 0); err != nil {
		t.Fatal(err)
	}
	left := ""
	err = d.QueryRowContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'goose%' AND name NOT LIKE 'sqlite_%' LIMIT 1`).Scan(&left)
	if err != sql.ErrNoRows {
		t.Fatalf("after going back there is still %q (%v)", left, err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

func TestOneItemHoweverItIsLinked(t *testing.T) {
	ctx := context.Background()
	d, err := Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.ExecContext(ctx, `INSERT INTO topics (id, name, slot) VALUES ('a', 'A', 'like')`); err != nil {
		t.Fatal(err)
	}
	for k, u := range []string{
		"https://www.example.com/story/?utm_source=feed", "http://example.com/story", "https://example.com/story#comments", "https://example.com/story?fbclid=1",
		"https://youtu.be/abcdefghijk", "https://www.youtube.com/watch?v=abcdefghijk&si=x", "https://m.youtube.com/watch?v=abcdefghijk", "https://music.youtube.com/watch?v=abcdefghijk",
	} {
		isNew, err := d.Put(ctx, Item{Topic: "a", Kind: "article", Title: "Story", URL: u})
		if err != nil {
			t.Fatal(err)
		}
		if want := k == 0 || k == 4; isNew != want {
			t.Errorf("%s: new is %v", u, isNew)
		}
	}
	var n int
	if err := d.QueryRowContext(ctx, `SELECT count(*) FROM items`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("%d items, want 2 (%v)", n, err)
	}
}

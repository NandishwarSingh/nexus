package library

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/NandishwarSingh/nexus/hub/internal/store"
)

func TestOwnThingsStayOutOfTheFeedUntilTheyAreLetIn(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	db, err := store.Open(ctx, filepath.Join(dir, "nexus.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	l, err := New(db, nil, dir, filepath.Join(dir, "tmp"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	add := func(name string) WorkView {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := l.addPart(ctx, path, Work{Kind: "album", Title: "Harbour songs"}, Part{Title: name}); err != nil {
			t.Fatal(err)
		}
		works, err := l.Works(ctx, false)
		if err != nil || len(works) != 1 {
			t.Fatalf("%d works, %v", len(works), err)
		}
		return works[0]
	}
	w := add("one.mp3")
	if !w.Quiet {
		t.Fatal("a new upload went straight into the feed")
	}
	if _, err := db.Exec(`UPDATE works SET quiet = 0 WHERE id = ?`, w.ID); err != nil {
		t.Fatal(err)
	}
	if w = add("two.mp3"); w.Quiet || len(w.Parts) != 2 {
		t.Fatalf("another song changed the owner's choice: quiet %v, %d songs", w.Quiet, len(w.Parts))
	}
}

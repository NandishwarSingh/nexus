-- +goose Up
CREATE TABLE bookmarks (
  id TEXT PRIMARY KEY, url TEXT NOT NULL UNIQUE, title TEXT NOT NULL DEFAULT '', site TEXT NOT NULL DEFAULT '',
  folder TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '', text TEXT NOT NULL DEFAULT '', img TEXT NOT NULL DEFAULT '',
  at INTEGER NOT NULL, gone INTEGER NOT NULL DEFAULT 0,
  state TEXT NOT NULL DEFAULT 'new' CHECK (state IN ('new','read','failed')), tries INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE VIRTUAL TABLE bookmarks_fts USING fts5(title, site, folder, note, text, content='bookmarks', content_rowid='rowid', tokenize='unicode61 remove_diacritics 2');
-- +goose StatementBegin
CREATE TRIGGER bookmarks_ai AFTER INSERT ON bookmarks BEGIN
  INSERT INTO bookmarks_fts(rowid, title, site, folder, note, text) VALUES (new.rowid, new.title, new.site, new.folder, new.note, new.text);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER bookmarks_ad AFTER DELETE ON bookmarks BEGIN
  INSERT INTO bookmarks_fts(bookmarks_fts, rowid, title, site, folder, note, text) VALUES ('delete', old.rowid, old.title, old.site, old.folder, old.note, old.text);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER bookmarks_au AFTER UPDATE OF title, site, folder, note, text ON bookmarks BEGIN
  INSERT INTO bookmarks_fts(bookmarks_fts, rowid, title, site, folder, note, text) VALUES ('delete', old.rowid, old.title, old.site, old.folder, old.note, old.text);
  INSERT INTO bookmarks_fts(rowid, title, site, folder, note, text) VALUES (new.rowid, new.title, new.site, new.folder, new.note, new.text);
END;
-- +goose StatementEnd

-- +goose Down
DROP TABLE bookmarks_fts;
DROP TABLE bookmarks;

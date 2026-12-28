-- +goose Up
CREATE TABLE topics (
  id TEXT PRIMARY KEY, name TEXT NOT NULL, about TEXT NOT NULL DEFAULT '', node TEXT NOT NULL DEFAULT '',
  slot TEXT NOT NULL DEFAULT 'like' CHECK (slot IN ('like','surprise','new','news')),
  because TEXT NOT NULL DEFAULT '', img TEXT NOT NULL DEFAULT '', since INTEGER NOT NULL DEFAULT 0, place INTEGER NOT NULL DEFAULT 100
) STRICT;
CREATE TABLE sources (
  id INTEGER PRIMARY KEY, kind TEXT NOT NULL, url TEXT NOT NULL UNIQUE, title TEXT NOT NULL DEFAULT '', topic TEXT NOT NULL REFERENCES topics(id),
  img TEXT NOT NULL DEFAULT '', every INTEGER NOT NULL DEFAULT 3600, next_at INTEGER NOT NULL DEFAULT 0, last_ok INTEGER NOT NULL DEFAULT 0,
  fails INTEGER NOT NULL DEFAULT 0, error TEXT NOT NULL DEFAULT '', etag TEXT NOT NULL DEFAULT '', modified TEXT NOT NULL DEFAULT '',
  allow_download INTEGER NOT NULL DEFAULT 0, found_by TEXT NOT NULL DEFAULT 'owner', trial_until INTEGER NOT NULL DEFAULT 0, off INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE TABLE items (
  id TEXT PRIMARY KEY, source INTEGER REFERENCES sources(id) ON DELETE SET NULL, topic TEXT NOT NULL REFERENCES topics(id), kind TEXT NOT NULL,
  title TEXT NOT NULL, by TEXT NOT NULL DEFAULT '', site TEXT NOT NULL DEFAULT '', url TEXT NOT NULL UNIQUE, date INTEGER NOT NULL, added INTEGER NOT NULL,
  lede TEXT NOT NULL DEFAULT '', body TEXT NOT NULL DEFAULT '', read_state TEXT NOT NULL DEFAULT '',
  img TEXT NOT NULL DEFAULT '', w INTEGER NOT NULL DEFAULT 0, h INTEGER NOT NULL DEFAULT 0, img_state TEXT NOT NULL DEFAULT '',
  yt TEXT NOT NULL DEFAULT '', src TEXT NOT NULL DEFAULT '', len INTEGER NOT NULL DEFAULT 0, views INTEGER NOT NULL DEFAULT 0, likes INTEGER NOT NULL DEFAULT 0,
  net TEXT NOT NULL DEFAULT '', who TEXT NOT NULL DEFAULT '', at TEXT NOT NULL DEFAULT '', av TEXT NOT NULL DEFAULT '',
  credit TEXT NOT NULL DEFAULT '', words TEXT NOT NULL DEFAULT '', kept INTEGER NOT NULL DEFAULT 0,
  why TEXT NOT NULL DEFAULT '', path TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX items_topic ON items(topic, date DESC);
CREATE INDEX items_date ON items(date DESC);
CREATE INDEX items_img ON items(img_state) WHERE img_state = '' AND img <> '';
CREATE INDEX items_read ON items(read_state) WHERE read_state = '' AND kind = 'article';
CREATE TABLE comments (item TEXT NOT NULL REFERENCES items(id) ON DELETE CASCADE, place INTEGER NOT NULL, who TEXT NOT NULL, text TEXT NOT NULL, up INTEGER NOT NULL DEFAULT 0, PRIMARY KEY (item, place)) STRICT;
CREATE VIRTUAL TABLE items_fts USING fts5(title, by, lede, body, words, content='items', content_rowid='rowid', tokenize='unicode61 remove_diacritics 2');
-- +goose StatementBegin
CREATE TRIGGER items_ai AFTER INSERT ON items BEGIN
  INSERT INTO items_fts(rowid, title, by, lede, body, words) VALUES (new.rowid, new.title, new.by, new.lede, new.body, new.words);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER items_ad AFTER DELETE ON items BEGIN
  INSERT INTO items_fts(items_fts, rowid, title, by, lede, body, words) VALUES ('delete', old.rowid, old.title, old.by, old.lede, old.body, old.words);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER items_au AFTER UPDATE OF title, by, lede, body, words ON items BEGIN
  INSERT INTO items_fts(items_fts, rowid, title, by, lede, body, words) VALUES ('delete', old.rowid, old.title, old.by, old.lede, old.body, old.words);
  INSERT INTO items_fts(rowid, title, by, lede, body, words) VALUES (new.rowid, new.title, new.by, new.lede, new.body, new.words);
END;
-- +goose StatementEnd

CREATE TABLE nodes (id TEXT PRIMARY KEY, label TEXT NOT NULL, kind TEXT NOT NULL DEFAULT '', about TEXT NOT NULL DEFAULT '', img TEXT NOT NULL DEFAULT '', topic TEXT NOT NULL DEFAULT '', looked INTEGER NOT NULL DEFAULT 0) STRICT;
CREATE INDEX nodes_label ON nodes(label COLLATE NOCASE);
CREATE TABLE links (a TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE, b TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE, how TEXT NOT NULL, source TEXT NOT NULL CHECK (source <> ''), found INTEGER NOT NULL, PRIMARY KEY (a, b, how)) STRICT, WITHOUT ROWID;
CREATE INDEX links_b ON links(b);
CREATE TABLE mentions (item TEXT NOT NULL REFERENCES items(id) ON DELETE CASCADE, node TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE, PRIMARY KEY (item, node)) STRICT, WITHOUT ROWID;
CREATE INDEX mentions_node ON mentions(node);

CREATE TABLE files (sha TEXT PRIMARY KEY, size INTEGER NOT NULL, mime TEXT NOT NULL DEFAULT '', added INTEGER NOT NULL, checked INTEGER NOT NULL DEFAULT 0, bad INTEGER NOT NULL DEFAULT 0) STRICT;
CREATE TABLE works (
  id TEXT PRIMARY KEY, kind TEXT NOT NULL CHECK (kind IN ('film','series','album')), title TEXT NOT NULL, by TEXT NOT NULL DEFAULT '', year INTEGER NOT NULL DEFAULT 0,
  quality TEXT NOT NULL DEFAULT '', langs TEXT NOT NULL DEFAULT '', cover TEXT NOT NULL DEFAULT '', added INTEGER NOT NULL, gone INTEGER NOT NULL DEFAULT 0, quiet INTEGER NOT NULL DEFAULT 0, topic TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE TABLE parts (
  id TEXT PRIMARY KEY, work TEXT NOT NULL REFERENCES works(id) ON DELETE CASCADE, title TEXT NOT NULL, by TEXT NOT NULL DEFAULT '', season INTEGER NOT NULL DEFAULT 0, episode INTEGER NOT NULL DEFAULT 0, track INTEGER NOT NULL DEFAULT 0,
  file TEXT NOT NULL REFERENCES files(sha), name TEXT NOT NULL, len REAL NOT NULL DEFAULT 0, img TEXT NOT NULL DEFAULT '', play TEXT NOT NULL DEFAULT '', state TEXT NOT NULL DEFAULT 'new', note TEXT NOT NULL DEFAULT '', subs TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX parts_work ON parts(work);
CREATE INDEX parts_file ON parts(file);
CREATE TABLE meta (k TEXT PRIMARY KEY, v TEXT NOT NULL) STRICT;
CREATE TABLE events (at INTEGER NOT NULL, what TEXT NOT NULL, text TEXT NOT NULL) STRICT;

-- +goose Down
DROP TABLE events; DROP TABLE meta; DROP TABLE parts; DROP TABLE works; DROP TABLE files; DROP TABLE mentions; DROP TABLE links; DROP TABLE nodes;
DROP TABLE items_fts; DROP TABLE comments; DROP TABLE items; DROP TABLE sources; DROP TABLE topics;

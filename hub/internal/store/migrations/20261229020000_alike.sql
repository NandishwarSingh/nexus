-- +goose Up
-- What YouTube Music plays after a song, nearest first; place 0 is the song itself. It is asked for every
-- song in the feed, so neither this table nor the asking says which ones the owner likes.
CREATE TABLE alike (yt TEXT NOT NULL, place INTEGER NOT NULL, other TEXT NOT NULL, title TEXT NOT NULL, by TEXT NOT NULL, views INTEGER NOT NULL, likes INTEGER NOT NULL, len INTEGER NOT NULL, PRIMARY KEY (yt, place)) STRICT, WITHOUT ROWID;
CREATE TABLE alike_asked (yt TEXT PRIMARY KEY, at INTEGER NOT NULL, n INTEGER NOT NULL) STRICT, WITHOUT ROWID;

-- +goose Down
DROP TABLE alike_asked;
DROP TABLE alike;

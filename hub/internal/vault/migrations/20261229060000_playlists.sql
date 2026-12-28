-- +goose Up
-- Playlists are the owner's own orderings of songs, kept in the encrypted database.
CREATE TABLE playlists (
  id TEXT PRIMARY KEY, name TEXT NOT NULL, about TEXT NOT NULL DEFAULT '',
  made INTEGER NOT NULL, changed INTEGER NOT NULL, gone INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE TABLE playlist_songs (
  list TEXT NOT NULL REFERENCES playlists(id) ON DELETE CASCADE, item TEXT NOT NULL,
  place INTEGER NOT NULL, at INTEGER NOT NULL, PRIMARY KEY (list, item)
) STRICT;

-- +goose Down
DROP TABLE playlist_songs;
DROP TABLE playlists;

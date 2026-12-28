-- +goose Up
-- What an assistant changed, with what it takes to put it back.
CREATE TABLE changes (id INTEGER PRIMARY KEY, at INTEGER NOT NULL, who TEXT NOT NULL, tool TEXT NOT NULL, what TEXT NOT NULL, back TEXT NOT NULL, undone INTEGER NOT NULL DEFAULT 0) STRICT;

-- +goose Down
DROP TABLE changes;

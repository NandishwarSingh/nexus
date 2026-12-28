-- +goose Up
-- What the owner wants to get done. Their own words, and only here.
CREATE TABLE aims (id INTEGER PRIMARY KEY, what TEXT NOT NULL, done INTEGER NOT NULL DEFAULT 0, off INTEGER NOT NULL DEFAULT 0, at INTEGER NOT NULL) STRICT;
-- What Claude read out of the likes and skips, newest last.
CREATE TABLE portraits (id INTEGER PRIMARY KEY, at INTEGER NOT NULL, votes INTEGER NOT NULL, text TEXT NOT NULL, rules TEXT NOT NULL, topics TEXT NOT NULL) STRICT;
-- Its mark for one thing, from 0 to 10, and which aim the thing helps.
CREATE TABLE picks (item TEXT PRIMARY KEY, fit REAL NOT NULL, why TEXT NOT NULL, aim INTEGER NOT NULL DEFAULT 0, help TEXT NOT NULL DEFAULT '', at INTEGER NOT NULL) STRICT;
-- What it went looking for, and how much of that came in.
CREATE TABLE hunts (id INTEGER PRIMARY KEY, at INTEGER NOT NULL, place TEXT NOT NULL, q TEXT NOT NULL, topic TEXT NOT NULL, why TEXT NOT NULL, aim INTEGER NOT NULL DEFAULT 0, seen INTEGER NOT NULL DEFAULT 0, found INTEGER NOT NULL DEFAULT 0, done INTEGER NOT NULL DEFAULT 0) STRICT;
-- +goose Down
DROP TABLE hunts;
DROP TABLE picks;
DROP TABLE portraits;
DROP TABLE aims;

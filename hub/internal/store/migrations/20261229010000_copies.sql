-- +goose Up
-- The hub's own copy of a video or an episode: the file's name, how big it is, and how often it was tried.
ALTER TABLE items ADD COLUMN copy TEXT NOT NULL DEFAULT '';
ALTER TABLE items ADD COLUMN copy_size INTEGER NOT NULL DEFAULT 0;
ALTER TABLE items ADD COLUMN copy_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE items ADD COLUMN copy_tries INTEGER NOT NULL DEFAULT 0;
CREATE INDEX items_copy ON items (copy_at) WHERE copy <> '';
-- A source the owner paused stays paused when the file with the sources is read again.
ALTER TABLE sources ADD COLUMN paused INTEGER NOT NULL DEFAULT 0;
-- When a source came, so what it brings can be marked as new, and what led to it.
ALTER TABLE sources ADD COLUMN since INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sources ADD COLUMN because TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE sources DROP COLUMN because;
ALTER TABLE sources DROP COLUMN since;
ALTER TABLE sources DROP COLUMN paused;
DROP INDEX items_copy;
ALTER TABLE items DROP COLUMN copy_tries;
ALTER TABLE items DROP COLUMN copy_at;
ALTER TABLE items DROP COLUMN copy_size;
ALTER TABLE items DROP COLUMN copy;

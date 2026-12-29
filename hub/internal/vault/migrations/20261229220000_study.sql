-- +goose Up
-- What was answered in study mode. A wrong answer comes back some days after "at".
CREATE TABLE study (
  post TEXT PRIMARY KEY, state TEXT NOT NULL DEFAULT '' CHECK (state IN ('','right','wrong','read')),
  misses INTEGER NOT NULL DEFAULT 0, at INTEGER NOT NULL DEFAULT 0, saved INTEGER NOT NULL DEFAULT 0
) STRICT, WITHOUT ROWID;

-- +goose Down
DROP TABLE study;

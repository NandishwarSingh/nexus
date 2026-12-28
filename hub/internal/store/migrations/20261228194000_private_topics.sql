-- +goose Up
-- Some topics say something about the owner, such as where they study. Visitors never see those.
ALTER TABLE topics ADD COLUMN private INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE topics DROP COLUMN private;

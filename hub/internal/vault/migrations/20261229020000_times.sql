-- +goose Up
-- How often something came by without being opened. A liked song that keeps being passed over waits longer.
ALTER TABLE shown ADD COLUMN times INTEGER NOT NULL DEFAULT 1;

-- +goose Down
ALTER TABLE shown DROP COLUMN times;

-- +goose Up
-- A source can cover more than its topic, so every item is held against the source's own words before it is shown.
ALTER TABLE sources ADD COLUMN must TEXT NOT NULL DEFAULT '';
ALTER TABLE sources ADD COLUMN never TEXT NOT NULL DEFAULT '';
-- What the door said: 1 is in, 0 is turned away, 2 waits until there is enough to judge by.
ALTER TABLE items ADD COLUMN fit INTEGER NOT NULL DEFAULT 1;
ALTER TABLE items ADD COLUMN refused TEXT NOT NULL DEFAULT '';
-- The reader's opinion: empty until it was asked, 'yes', or the reason against it.
ALTER TABLE items ADD COLUMN opinion TEXT NOT NULL DEFAULT '';
-- The owner let it in, whatever the door says.
ALTER TABLE items ADD COLUMN let INTEGER NOT NULL DEFAULT 0;
-- The owner added it, so visitors don't see it.
ALTER TABLE items ADD COLUMN mine INTEGER NOT NULL DEFAULT 0;
UPDATE items SET mine = 1 WHERE why = 'You added this yourself.';
-- How much of a topic the owner asked for: 3 is a lot, 0.5 is sometimes, 0 is not any more.
ALTER TABLE topics ADD COLUMN weight REAL NOT NULL DEFAULT 1;
CREATE INDEX items_fit ON items (topic, fit, date);

-- +goose Down
DROP INDEX items_fit;
ALTER TABLE topics DROP COLUMN weight;
ALTER TABLE items DROP COLUMN mine;
ALTER TABLE items DROP COLUMN let;
ALTER TABLE items DROP COLUMN opinion;
ALTER TABLE items DROP COLUMN refused;
ALTER TABLE items DROP COLUMN fit;
ALTER TABLE sources DROP COLUMN never;
ALTER TABLE sources DROP COLUMN must;

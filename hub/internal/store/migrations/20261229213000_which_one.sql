-- +goose Up
-- Which Wikidata page a thing is, so a wrong match can be seen and put right. Empty is not known yet, '-' is no page at all.
ALTER TABLE nodes ADD COLUMN wd TEXT NOT NULL DEFAULT '';
UPDATE nodes SET wd = id WHERE id GLOB 'Q[0-9]*' AND substr(id, 2) NOT GLOB '*[^0-9]*';
CREATE INDEX nodes_wd ON nodes (wd) WHERE wd <> '';
-- An ordinary word that is also the name of a song counted as a mention of the song, so every item is read again.
DELETE FROM mentions;
DELETE FROM meta WHERE k = 'mentioned';

-- +goose Down
DROP INDEX nodes_wd;
ALTER TABLE nodes DROP COLUMN wd;

-- +goose Up
-- Articles read before line ends inside a paragraph were understood are read once more.
UPDATE items SET read_state = '' WHERE kind = 'article' AND read_state = 'read' AND NOT kept;
DELETE FROM events WHERE what = 'problem';

-- +goose Down
SELECT 1;

-- +goose Up
-- Shorts were held against their topic like everything else. On the page that scrolls that's no fault,
-- so what was turned away for it is read again.
UPDATE items SET opinion = '' WHERE kind = 'short' AND opinion NOT IN ('', 'yes') AND kept = 0 AND mine = 0;

-- +goose Down
SELECT 1;

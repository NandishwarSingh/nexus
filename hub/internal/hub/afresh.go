package hub

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
)

// learnt is everything the feed goes by that came from watching the owner. What they saved, wrote, made or
// put in the library isn't in it, and neither is where they stopped in a film.
var learnt = []struct{ table, cols, which string }{
	{"marks", "item, what, at, topic, slot", "what IN ('up', 'down', 'seen') OR (what = 'done' AND item NOT LIKE 'lib-%')"},
	{"shown", "item, at, slot, times", "true"},
	{"interests", "name, kind, n, last, topic", "true"},
	{"portraits", "id, at, votes, text, rules, topics", "true"},
	{"picks", "item, fit, why, aim, help, at", "true"},
	{"hunts", "id, at, place, q, topic, why, aim, seen, found, done", "true"},
	{"topic_prefs", "topic, muted, followed, kept, until", "true"},
	{"prefs", "k, v", "k LIKE 'weight:%'"},
}

// wentLooking is what stands on everything the hub found by itself.
const wentLooking = "Nexus went looking for this."

// StartOver forgets what was learnt, and gives the number that puts it back.
func (h *Hub) StartOver(ctx context.Context, who string) (int64, error) {
	var do, back []Step
	err := h.Vault.With(func(db *sql.DB) error {
		for _, l := range learnt {
			var rows string
			if err := db.QueryRowContext(ctx, `SELECT json_group_array(json_array(`+l.cols+`)) FROM `+l.table+` WHERE `+l.which).Scan(&rows); err != nil {
				return err
			}
			values := make([]string, strings.Count(l.cols, ",")+1)
			for i := range values {
				values[i] = "value ->> " + string(rune('0'+i))
			}
			do = append(do, locked(`DELETE FROM `+l.table+` WHERE `+l.which))
			back = append(back, locked(`INSERT OR REPLACE INTO `+l.table+` (`+l.cols+`) SELECT `+strings.Join(values, ", ")+` FROM json_each(?)`, rows))
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	// What it went looking for because of all that goes too.
	var found string
	if err := h.DB.QueryRowContext(ctx, `SELECT json_group_array(id) FROM items WHERE mine = 1 AND why = ?`, wentLooking).Scan(&found); err != nil {
		return 0, err
	}
	do = append(do, step(`UPDATE items SET mine = 0 WHERE id IN (SELECT value FROM json_each(?))`, found),
		locked(`INSERT INTO prefs (k, v) VALUES ('brain-again', '1') ON CONFLICT (k) DO UPDATE SET v = '1'`))
	back = append(back, step(`UPDATE items SET mine = 1 WHERE id IN (SELECT value FROM json_each(?))`, found))
	id, err := h.change(ctx, who, "start_over", "Forgot what you liked, skipped and opened", do, back)
	if err != nil {
		return 0, err
	}
	h.Wake()
	return id, h.DB.Judge(ctx, 0)
}

func (h *Hub) afreshRoutes(on route2) {
	on("POST /api/taste/forget", func(w http.ResponseWriter, r *http.Request) error {
		id, err := h.StartOver(r.Context(), "you")
		if err != nil {
			return err
		}
		return reply(w, map[string]int64{"change": id})
	})
}

package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// Blocker is what Pi-hole on the same machine says about its day.
type Blocker struct {
	Asked   int `json:"asked"`
	Blocked int `json:"blocked"`
	Lists   int `json:"lists"`
}

func blocker(ctx context.Context) *Blocker {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:8053/api/stats/summary", nil)
	if err != nil {
		return nil
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	var s struct {
		Queries struct{ Total, Blocked int }
		Gravity struct {
			Domains int `json:"domains_being_blocked"`
		}
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&s) != nil {
		return nil
	}
	return &Blocker{s.Queries.Total, s.Queries.Blocked, s.Gravity.Domains}
}

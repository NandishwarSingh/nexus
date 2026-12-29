package hub_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
)

type learntSoFar struct {
	Marks struct {
		Votes       map[string]string
		Saved, Seen []string
		Muted       []string
	}
}

func (s *site) learnt() (out learntSoFar) {
	s.t.Helper()
	if err := json.Unmarshal([]byte(s.want(200, s.ask("GET", "/api/boot", nil))), &out); err != nil {
		s.t.Fatal(err)
	}
	return out
}

func TestStartingOverForgetsAndCanBePutBack(t *testing.T) {
	s := open(t)
	s.want(200, s.ask("POST", "/api/vault/password", map[string]string{"next": "a long password"}))
	ids := []string{"boat1", "boat2", "boat3"}
	for _, id := range ids {
		if _, err := s.hub.DB.Exec(`INSERT INTO items (id, kind, title, by, site, url, topic, date, added) VALUES (?, 'article', ?, 'Harbour Talks', 'harbour.example', 'https://harbour.example/' || ?, 'boats', unixepoch(), unixepoch())`, id, "About "+id, id); err != nil {
			t.Fatal(err)
		}
	}
	for k, what := range []string{"up", "down", "save"} {
		s.want(200, s.ask("PUT", "/api/marks/"+ids[k]+"/"+what, nil))
	}
	before := s.learnt()
	if before.Marks.Votes[ids[0]] != "up" || before.Marks.Votes[ids[1]] != "down" || !slices.Contains(before.Marks.Saved, ids[2]) {
		t.Fatalf("the marks weren't kept: %+v", before.Marks)
	}

	var c struct{ Change int64 }
	if err := json.Unmarshal([]byte(s.want(200, s.ask("POST", "/api/taste/forget", nil))), &c); err != nil {
		t.Fatal(err)
	}
	after := s.learnt()
	if len(after.Marks.Votes) != 0 || len(after.Marks.Seen) != 0 {
		t.Errorf("something is still remembered: %+v", after.Marks)
	}
	if !slices.Contains(after.Marks.Saved, ids[2]) {
		t.Error("what was saved is gone")
	}

	s.want(200, s.ask("POST", fmt.Sprintf("/api/changes/%d/undo", c.Change), nil))
	if back := s.learnt(); back.Marks.Votes[ids[0]] != "up" || back.Marks.Votes[ids[1]] != "down" {
		t.Errorf("putting it back lost something: %+v", back.Marks)
	}
}

func TestStartingOverNeedsAnOpenVault(t *testing.T) {
	s := open(t)
	s.want(200, s.ask("POST", "/api/vault/password", map[string]string{"next": "a long password"}))
	s.want(200, s.ask("POST", "/api/vault/lock", nil))
	s.want(423, s.ask("POST", "/api/taste/forget", nil))
}

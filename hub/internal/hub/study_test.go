package hub_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

type studied struct {
	Posts    struct{ Posts []struct{ ID string } }
	Drawings string
	Marks    map[string]struct {
		State  string
		Misses int
		At     string
		Saved  bool
	}
}

func (s *site) study() (out studied) {
	s.t.Helper()
	if err := json.Unmarshal([]byte(s.want(200, s.ask("GET", "/api/study", nil))), &out); err != nil {
		s.t.Fatal(err)
	}
	return out
}

func (s *site) lesson(name, text string) {
	s.t.Helper()
	s.hub.Study = filepath.Join(s.dir, "study")
	if err := os.MkdirAll(s.hub.Study, 0o700); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.hub.Study, name), []byte(text), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

func TestAnswersAreKeptInTheVault(t *testing.T) {
	s := open(t)
	s.lesson("posts.json", `{"posts": [{"id": "q-knots"}]}`)
	s.want(200, s.ask("POST", "/api/vault/password", map[string]string{"next": "a long password"}))
	s.want(200, s.ask("PUT", "/api/study/q-knots", map[string]string{"state": "wrong"}))
	s.want(200, s.ask("PUT", "/api/study/q-knots", map[string]string{"state": "wrong"}))
	s.want(200, s.ask("PUT", "/api/study/q-knots", map[string]bool{"saved": true}))
	if m := s.study().Marks["q-knots"]; m.State != "wrong" || m.Misses != 2 || m.At == "" || !m.Saved {
		t.Fatalf("after two wrong answers: %+v", m)
	}
	s.want(200, s.ask("PUT", "/api/study/q-knots", map[string]string{"state": "right"}))
	if m := s.study().Marks["q-knots"]; m.State != "right" || m.Misses != 2 || !m.Saved {
		t.Fatalf("a right answer keeps how often it went wrong and that it's saved: %+v", m)
	}
	for _, b := range []any{map[string]string{"state": "maybe"}, map[string]string{}, map[string]any{"state": "right", "saved": true}} {
		s.want(400, s.ask("PUT", "/api/study/q-knots", b))
	}
	s.want(200, s.ask("POST", "/api/vault/lock", nil))
	// The posts can still be read while it's locked, but nothing about the answers.
	if got := s.study(); len(got.Posts.Posts) != 1 || got.Posts.Posts[0].ID != "q-knots" || len(got.Marks) != 0 {
		t.Fatalf("with a locked vault: %+v", got)
	}
	s.want(423, s.ask("PUT", "/api/study/q-knots", map[string]string{"state": "wrong"}))
}

func TestNewStudyPostsNeedNoRestart(t *testing.T) {
	s := open(t)
	s.want(404, s.ask("GET", "/api/study", nil))
	if b := s.want(200, s.ask("GET", "/api/boot", nil)); !strings.Contains(b, `"study":false`) {
		t.Fatal("study mode is offered without anything to study")
	}
	s.lesson("posts.json", `{"posts": []}`)
	s.lesson("drawings.js", `export default 1`)
	if b := s.want(200, s.ask("GET", "/api/boot", nil)); !strings.Contains(b, `"study":true`) {
		t.Fatal("study mode isn't offered")
	}
	one := s.study().Drawings
	if got := s.want(200, s.ask("GET", one, nil)); got != "export default 1" {
		t.Fatalf("got %q", got)
	}
	s.lesson("posts.json", `{"posts": [{"id": "new"}]}`)
	s.lesson("drawings.js", `export default 2`)
	if got := s.study(); len(got.Posts.Posts) != 1 || got.Drawings == one {
		t.Fatalf("still the old ones: %+v", got)
	}
	s.lesson("knots.jpg", "a picture")
	if w := s.ask("GET", "/study/knots.jpg", nil); w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" || w.Body.String() != "a picture" {
		t.Fatalf("a picture: %d %s", w.Code, w.Body)
	}
	for _, p := range []string{"/study/posts.json", "/study/..%2Fnexus.db", "/study/none.jpg", "/study/.jpg"} {
		s.want(404, s.ask("GET", p, nil))
	}
	s.lesson("posts.json", `{"posts": [`)
	s.want(500, s.ask("GET", "/api/study", nil))
}

func TestVisitorsDontHearAboutStudying(t *testing.T) {
	s := open(t)
	s.lesson("posts.json", `{"posts": [{"id": "secret-subject"}]}`)
	s.lesson("drawings.js", `export default "secret-subject"`)
	s.lesson("secret.jpg", "secret-subject")
	h := s.hub.Visitors().GuestHandler(host, fstest.MapFS{"index.html": {Data: []byte("<!doctype html><html lang=\"en\">app")}}, func() bool { return true })
	if b := s.visit(h, "GET", "/api/boot").Body.String(); !strings.Contains(b, `"study":false`) {
		t.Fatalf("a visitor is told: %s", b)
	}
	for _, p := range []string{"/api/study", "/study/drawings.js", "/study/secret.jpg", "/study/posts.json", "/study/"} {
		if w := s.visit(h, "GET", p); w.Code != 404 || strings.Contains(w.Body.String(), "secret-subject") {
			t.Errorf("%s: %d %s", p, w.Code, w.Body)
		}
	}
	if w := s.visit(h, "PUT", "/api/study/secret-subject"); w.Code != 404 && w.Code != 405 {
		t.Errorf("a visitor could answer: %d", w.Code)
	}
}

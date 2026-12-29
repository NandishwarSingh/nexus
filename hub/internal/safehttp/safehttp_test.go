package safehttp

import "testing"

func TestOnlyWikimediaIsToldWhoAsks(t *testing.T) {
	for host, want := range map[string]string{
		"www.wikidata.org": Named, "query.wikidata.org": Named, "commons.wikimedia.org": Named, "wikipedia.org": Named,
		"www.youtube.com": Agent, "notwikidata.org": Agent, "wikidata.org.example.com": Agent,
	} {
		if got := agent(host); got != want {
			t.Errorf("%s gets %q", host, got)
		}
	}
}

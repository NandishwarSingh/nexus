package hub

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestALoginPageIsntTheInternet(t *testing.T) {
	page := httptest.NewTLSServer(http.RedirectHandler("http://login.example/", http.StatusFound))
	was := wellKnown
	t.Cleanup(func() { page.Close(); wellKnown = was })
	wellKnown = map[string]string{page.Listener.Addr().String(): "one.one.one.one"}
	if Online(t.Context()) {
		t.Error("something that only pretends to be the internet was taken for it")
	}
}

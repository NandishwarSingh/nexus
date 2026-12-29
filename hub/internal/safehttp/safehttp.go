// Package safehttp fetches pages from the internet without letting them point us back at our own network.
package safehttp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"syscall"
	"time"
)

const Agent = "Mozilla/5.0 (compatible; NexusReader/1.0; personal feed reader)"

// Named says who is asking. Wikimedia lets a program that gives an address to write to ask two hundred
// times a minute and every other one ten times, so its sites get the page of this project.
const Named = "NexusBot/1.0 (https://github.com/NandishwarSingh/nexus) Go-http-client/2.0"

var wikimedia = regexp.MustCompile(`(?:^|\.)(?:wikidata|wikipedia|wikimedia)\.org$`)

func agent(host string) string {
	if wikimedia.MatchString(host) {
		return Named
	}
	return Agent
}

var ErrPrivate = errors.New("that address is on a private network")

var tailnet = netip.MustParsePrefix("100.64.0.0/10")

func allowed(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() && !tailnet.Contains(ip)
}

// Client checks the address it is really about to connect to, so a name that changes its answer can't get past it.
var Client = &http.Client{
	Timeout: 45 * time.Second,
	Transport: &http.Transport{
		DialContext: (&net.Dialer{Timeout: 10 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
			a, err := netip.ParseAddrPort(address)
			if err != nil || !allowed(a.Addr()) {
				return ErrPrivate
			}
			return nil
		}}).DialContext,
		MaxIdleConnsPerHost: 2, IdleConnTimeout: 30 * time.Second, TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 25 * time.Second, ForceAttemptHTTP2: true,
	},
	CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 6 || (r.URL.Scheme != "http" && r.URL.Scheme != "https") {
			return errors.New("too many or odd redirects")
		}
		return nil
	},
}

type StatusError int

func (e StatusError) Error() string { return fmt.Sprintf("the site answered %d", int(e)) }

// Get reads a page of at most max bytes. The response is returned for its headers, its body is already read.
func Get(ctx context.Context, url string, max int64, header map[string]string) ([]byte, *http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, nil, err
	}
	return Do(req, max, header)
}

// Do sends a request and reads an answer of at most max bytes.
func Do(req *http.Request, max int64, header map[string]string) ([]byte, *http.Response, error) {
	req.Header.Set("User-Agent", agent(req.URL.Hostname()))
	req.Header.Set("Accept-Language", "en-IN,en;q=0.9,hi;q=0.6")
	for k, v := range header {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	res, err := Client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotModified {
		return nil, res, nil
	}
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusCreated {
		return nil, res, StatusError(res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil {
		return nil, res, err
	}
	if int64(len(b)) > max {
		return nil, res, fmt.Errorf("bigger than %d bytes", max)
	}
	return b, res, nil
}

package sources

import (
	"crypto/sha1"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
)

// recorded is one recorded reply.
type recorded struct {
	status int
	header map[string]string
	body   string
}

// fakeHTTP answers "METHOD url" from recorded replies and records every request that reached it; a request it has none recorded for is a
// network error, so a reader that asks for something unexpected fails instead of reaching the network.
type fakeHTTP struct {
	mu     sync.Mutex
	routes map[string]recorded
	answer func(*http.Request) (recorded, bool) // replies to what no route is recorded for
	seen   []*http.Request
	bodies []string
}

func (f *fakeHTTP) RoundTrip(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = append(f.seen, req)
	body := ""
	if req.Body != nil {
		data, _ := io.ReadAll(req.Body)
		body = string(data)
	}
	f.bodies = append(f.bodies, body)
	a, ok := f.routes[req.Method+" "+req.URL.String()]
	if !ok && f.answer != nil {
		a, ok = f.answer(req)
	}
	if !ok {
		return nil, errors.New("no reply recorded for " + req.Method + " " + req.URL.String())
	}
	h := http.Header{}
	for k, v := range a.header {
		h.Set(k, v)
	}
	return &http.Response{StatusCode: a.status, Header: h, Body: io.NopCloser(strings.NewReader(a.body)), Request: req}, nil
}

// client is the HTTP client that reaches only the recorded replies.
func (f *fakeHTTP) client() *http.Client { return &http.Client{Transport: f} }

func (f *fakeHTTP) urls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, r := range f.seen {
		out = append(out, r.Method+" "+r.URL.String())
	}
	return out
}

func okReply(body string) recorded { return recorded{status: 200, body: body} }

// fakeGitHub answers GETs like GitHub does: a body it has for the path and query as sent, with an ETag, and 304 for a request that sends that
// ETag. The matching-refs endpoint ignores per_page and page, as GitHub's does, and gives the same list whatever the query. It stops
// answering past cap requests, so a reader that never stops fails its test instead of hanging it. log is every GET it answered, with its status.
type fakeGitHub struct {
	mu     sync.Mutex
	bodies map[string]string // path and query as sent -> body
	refs   string            // the body of every matching-refs request
	cap    int
	log    []answered
}

type answered struct {
	target string
	status int
}

func (f *fakeGitHub) reply(req *http.Request) (recorded, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if req.Method != http.MethodGet || len(f.log) >= f.cap {
		return recorded{}, false
	}
	target, body, found := req.URL.RequestURI(), "", false
	if strings.Contains(req.URL.Path, "/git/matching-refs/") {
		target, body, found = req.URL.Path, f.refs, true
	} else {
		body, found = f.bodies[target]
	}
	status := http.StatusOK
	etag := fmt.Sprintf(`"%x"`, sha1.Sum([]byte(body)))
	switch {
	case !found:
		status, body = http.StatusNotFound, ""
	case req.Header.Get("If-None-Match") == etag:
		status, body = http.StatusNotModified, ""
	}
	f.log = append(f.log, answered{target, status})
	return recorded{status: status, header: map[string]string{"ETag": etag}, body: body}, true
}

// since is every GET answered after the first mark of them, in order.
func (f *fakeGitHub) since(mark int) []answered {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]answered(nil), f.log[mark:]...)
}

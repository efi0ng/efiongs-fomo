package sources

import (
	"errors"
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

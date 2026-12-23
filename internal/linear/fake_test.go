package linear

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// request is what the fake server saw.
type request struct {
	path, auth, query, method, ctype string
	body                             []byte
	vars                             *Object
	form                             url.Values
}

// fakeServer is a stand-in Linear on 127.0.0.1. reply answers each request with a status and a JSON body.
type fakeServer struct {
	*httptest.Server
	mu   sync.Mutex
	seen []request
}

func newFake(t *testing.T, reply func(request) (int, string)) *fakeServer {
	t.Helper()
	f := &fakeServer{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		req := request{path: r.URL.Path, auth: r.Header.Get("Authorization"), method: r.Method,
			ctype: r.Header.Get("Content-Type"), body: body}
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
			req.form, _ = url.ParseQuery(string(body))
		} else if v, err := Decode(strings.NewReader(string(body))); err == nil {
			o := asObject(v)
			req.query, _ = o.Get("query").(string)
			req.vars = asObject(o.Get("variables"))
		}
		f.mu.Lock()
		f.seen = append(f.seen, req)
		f.mu.Unlock()
		status, out := reply(req)
		w.WriteHeader(status)
		io.WriteString(w, out)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeServer) requests() []request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]request{}, f.seen...)
}

// isolate blanks every login and cache variable so no test reads a real login or cache, and works in a new folder.
func isolate(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"SECRETS_FILES", "SETTINGS_FILE", "LINEAR_API_KEY", "LINEAR_CLIENT_ID",
		"LINEAR_CLIENT_SECRET", "LINEAR_OWNER", "LINEAR_API_URL", "LOCALAPPDATA", "XDG_CACHE_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(name, "")
	}
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Chdir(dir)
	return dir
}

// testClient sends to the fake with login, bypassing the stand-in guard that NewClient applies.
func testClient(f *fakeServer, login Login) *Client {
	return &Client{endpoint: f.URL + "/graphql", login: login, http: f.Client()}
}

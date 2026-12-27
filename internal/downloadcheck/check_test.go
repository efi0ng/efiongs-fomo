package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/pins"
)

// Only a file that is gone fails the check: a server error and no answer are said and no more. A pin with an npm name is
// asked of the registry, and the newest release is asked for each file its manifest names and for its scripts.
func TestTheDownloadCheckFailsOnlyForAFileThatIsGone(t *testing.T) {
	status := map[string]int{"/tool-1.tar.gz": 404, "/tool-1.zip": 500, "/npm/@made-up/harness/2": 410, "/releases/latest/download/first-download.ps1": 404,
		"/releases/download/v0.1/thing-linux-amd64": 404}
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		if code := status[r.URL.Path]; code != 0 {
			w.WriteHeader(code)
			return
		}
		_, _ = io.WriteString(w, `{"suite":"v0.1","tools":{"thing":{"files":{"linux-amd64":{"name":"thing-linux-amd64"}}}}}`)
	}))
	defer server.Close()

	var out strings.Builder
	c := checker{client: server.Client(), out: &out}
	c.pins([]pins.Tool{
		{Name: "tool", Version: "1", Program: "tool", Linux: pins.Download{URL: server.URL + "/tool-{version}.tar.gz"}, Windows: pins.Download{URL: server.URL + "/tool-{version}.zip"}},
		{Name: "harness", Version: "2", Npm: "@made-up/harness"},
		{Name: "away", Version: "3", Program: "away", Linux: pins.Download{URL: "http://127.0.0.1:1/away"}},
	}, server.URL+"/npm")
	c.release(server.URL + "/releases")
	code := c.end()

	got := out.String()
	for _, want := range []string{"gone: tool 1 linux-amd64: " + server.URL + "/tool-1.tar.gz", "not checked: tool 1 windows-amd64:", "gone: harness 2:",
		"no answer: away 3 linux-amd64:", "gone: first-download.ps1", "gone: thing-linux-amd64 of v0.1", "4 gone"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if code != 1 || !strings.Contains(strings.Join(asked, " "), "/releases/latest/download/first-download.sh") {
		t.Errorf("status %d, asked %v", code, asked)
	}
	gone := checker{client: server.Client(), out: io.Discard}
	gone.ask("there", server.URL+"/there")
	gone.ask("broken", server.URL+"/tool-1.zip")
	gone.ask("away", "http://127.0.0.1:1/away")
	if code := gone.end(); code != 0 {
		t.Errorf("nothing gone: status %d", code)
	}
}

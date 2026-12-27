package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
)

// A central Droplet's daemon files its issues with the Droplet's own Linear login, which the `.env` of the Factory's
// release folder names; a product's copy is data, and a login its `.env` names is never taken. A daemon whose file has
// no [update] table files with the login its copy's `.env` names.
func TestTheDaemonFilesWithItsOwnLinearLoginNeverAProductCopys(t *testing.T) {
	var used string
	transport := http.DefaultTransport // Linear's address is the real one: no request may leave the test
	http.DefaultTransport = roundTrip(func(r *http.Request) (*http.Response, error) {
		used = r.Header.Get("Authorization")
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Request: r,
			Body: io.NopCloser(strings.NewReader(`{"errors":[{"message":"only the login is looked at"}]}`))}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = transport })
	home, droplet, copy := t.TempDir(), t.TempDir(), t.TempDir()
	for name, value := range map[string]string{"HOME": home, "XDG_CONFIG_HOME": home, "XDG_CACHE_HOME": home, "LINEAR_API_URL": "",
		"LINEAR_API_KEY": "", "LINEAR_CLIENT_ID": "", "LINEAR_CLIENT_SECRET": "", "SECRETS_FILES": "", "SETTINGS_FILE": "", "FOMO_IDENTITY": ""} {
		t.Setenv(name, value)
	}
	gitfixture.Write(t, home, "secrets.env", "LINEAR_API_KEY=lin-droplet\n")
	gitfixture.Write(t, droplet, ".env", "SECRETS_FILES="+filepath.Join(home, "secrets.env")+"\n")
	gitfixture.Write(t, copy, ".env", "LINEAR_API_KEY=lin-product\n")
	gitfixture.Write(t, copy, "factory.toml", "linear_team = \"ACME\"\n")

	facts := queue.Facts{Checks: []queue.Check{{Name: "watch", Command: []string{"p"}, Priority: "low"}}}
	started := time.Now()
	for name, c := range map[string]struct {
		host daemon.Host
		want string
	}{
		"a central Droplet":       {daemon.Host{Update: &daemon.Update{Release: droplet}}, "lin-droplet"},
		"a daemon with no update": {daemon.Host{}, "lin-product"},
	} {
		used = ""
		e := daemon.Entry{Checkout: copy, Dir: t.TempDir(), Schedule: []daemon.Schedule{{Name: "watch", Task: daemon.TaskCheck + "watch"}}}
		tasks, err := scheduleTasks(c.host, e, facts, nil, "", githubClients{}, func(string) {})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(e.Dir, "watch"), 0o755); err != nil {
			t.Fatal(err)
		}
		gitfixture.Write(t, e.Dir, "watch/job.json", `{"started":"`+started.Add(time.Second).Format(time.RFC3339Nano)+`","summary":"1 gone","finding":{"key":"a","title":"t","text":"x"}}`)
		_, _ = tasks["watch"].Finish(context.Background(), daemon.Job{Started: started}, started)
		if used != c.want {
			t.Errorf("%s: the issue was filed with %q, want %q", name, used, c.want)
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

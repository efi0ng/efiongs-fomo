package main

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/pages"
)

func runIn(dir string, args ...string) (code int, out, errs string) {
	var o, e bytes.Buffer
	code = run(args, &o, &e, dir, strings.NewReader(""), pages.Env{Environ: []string{}, Home: filepath.Join(dir, "no-home")})
	return code, o.String(), e.String()
}

func TestExitCodesLinesAndTheOptionAfterTheFile(t *testing.T) {
	gitfixture.Isolate(t)
	root, err := filepath.EvalSymlinks(t.TempDir()) // the tool prints resolved paths
	if err != nil {
		t.Fatal(err)
	}
	bare := filepath.Join(root, "pages.git")
	gitfixture.Git(t, root, "init", "--bare", "-b", "main", bare)
	project := filepath.Join(root, "project")
	gitfixture.Write(t, project, "efiongs-fomo-pages.toml", "team = \"TST\"\nrepository = '"+filepath.ToSlash(bare)+"'\nbase = \"https://pages.example/\"\n")
	gitfixture.Write(t, root, "r.html", "<p>x</p>")
	file := filepath.Join(root, "r.html")

	code, out, _ := runIn(project, "publish", file, "--to", "TST-1/r.html")
	if lines := strings.Split(strings.TrimSpace(out), "\n"); code != 0 || lines[len(lines)-1] != "https://pages.example/TST/TST-1/r.html" {
		t.Errorf("publish FILE --to X: exit %d, %q", code, out)
	}
	if code, out, _ := runIn(project, "list"); code != 0 || out != "https://pages.example/TST/TST-1/r.html\n" {
		t.Errorf("list: exit %d, %q", code, out)
	}
	if code, out, errs := runIn(project, "remove", "TST-1/nope.html"); code != 1 || out != "" || errs != "error: no such page: TST/TST-1/nope.html\n" {
		t.Errorf("remove a missing page: exit %d, %q, %q", code, out, errs)
	}
	if code, _, errs := runIn(project, "publish", file); code != 2 || !strings.Contains(errs, "--to is required") {
		t.Errorf("publish with no --to: exit %d, %q", code, errs)
	}
	if code, _, _ := runIn(project); code != 2 {
		t.Errorf("no command: exit %d", code)
	}
	if code, _, errs := runIn(project, "publish", "./sub//gone.html/", "--to", "TST-1/r.html"); code != 1 || errs != "error: no such file: "+filepath.FromSlash("sub/gone.html")+"\n" {
		t.Errorf("a missing file is named as Python's Path prints it: exit %d, %q", code, errs)
	}
	os.Remove(filepath.Join(project, "efiongs-fomo-pages.toml"))
	if code, _, errs := runIn(project, "list", "BAD/NAME"); code != 3 || !strings.HasPrefix(errs, "not published: no efiongs-fomo-pages.toml") {
		t.Errorf("list with a bad name and no settings: exit %d, %q (settings are read first)", code, errs)
	}
	code, out, errs := runIn(project, "publish", file, "--to", "TST-1/r.html")
	if want := "not published: no efiongs-fomo-pages.toml in " + project + " or above\n" + file + "\n"; code != 3 || out != "" || errs != want {
		t.Errorf("no settings: exit %d, %q, %q, want %q", code, out, errs, want)
	}
}

func TestVersionLineNamesTheSuite(t *testing.T) {
	code, out, _ := runIn(".", "--version")
	if code != 0 || !strings.HasPrefix(out, "pages v"+Version+" (efiongs-fomo ") || !strings.HasSuffix(out, ")\n") {
		t.Errorf("exit %d, %q", code, out)
	}
}

func TestCredentialAnswersNothingToStoreEraseAndOtherHostsAndAsksTheAppOnlyForGitHub(t *testing.T) {
	env := pages.Env{Environ: []string{}, Home: t.TempDir()} // no machine settings: a token cannot be asked
	call := func(request string, args ...string) (int, string, string) {
		var o, e bytes.Buffer
		code := run(append([]string{"credential", "--repo", "example-org/pages-test", "--settings-from", t.TempDir()}, args...), &o, &e, ".", strings.NewReader(request), env)
		return code, o.String(), e.String()
	}
	for _, c := range []struct{ op, request string }{
		{"store", "protocol=https\nhost=github.com\n\n"}, {"erase", "protocol=https\nhost=github.com\n\n"}, {"get", "protocol=https\nhost=example.com\n\n"},
	} {
		if code, out, errs := call(c.request, c.op); code != 0 || out != "" || errs != "" {
			t.Errorf("%s %q: code %d, stdout %q, stderr %q", c.op, c.request, code, out, errs)
		}
	}
	code, out, errs := call("protocol=https\nhost=github.com\n\n", "get")
	if code != 1 || out != "" || !strings.Contains(errs, "GITHUB_AGENT_CLIENT_ID") {
		t.Errorf("get for github.com without the App's settings: code %d, stdout %q, stderr %q", code, out, errs)
	}
	if code, _, _ := runIn(".", "credential", "get"); code != 2 {
		t.Errorf("no --repo: code %d", code)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The App is asked for a token for the pages repository alone, with push rights only, and when it refuses, the
// repository's name stays out of what the command prints.
func TestCredentialAsksForThePagesRepositoryAloneAndNeverPrintsItsName(t *testing.T) {
	dir := t.TempDir()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pemFile := filepath.Join(dir, "app.pem")
	if err := os.WriteFile(pemFile, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), 0o600); err != nil {
		t.Fatal(err)
	}
	env := pages.Env{Home: t.TempDir(), Environ: []string{"GITHUB_AGENT_CLIENT_ID=app-test", "GITHUB_OWNER_LOGIN=example-org", "GITHUB_AGENT_APP_KEY_FILE=" + pemFile}}
	var seen []string
	var grant string
	refuse := false
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = roundTrip(func(r *http.Request) (*http.Response, error) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		reply := func(code int, body string) (*http.Response, error) {
			return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
		}
		switch {
		case refuse:
			return reply(404, `{"message":"Not Found"}`)
		case r.Method == "GET":
			return reply(200, `{"id":7}`)
		}
		b, _ := io.ReadAll(r.Body)
		grant = string(b)
		return reply(201, `{"token":"ghs_`+strings.Repeat("0", 36)+`","expires_at":"2099-01-01T00:00:00Z"}`)
	})
	call := func() (int, string, string) {
		var o, e bytes.Buffer
		code := run([]string{"credential", "--repo", "example-org/pages-test", "--settings-from", dir, "get"}, &o, &e, ".",
			strings.NewReader("protocol=https\nhost=github.com\n\n"), env)
		return code, o.String(), e.String()
	}
	if code, out, errs := call(); code != 0 || !strings.Contains(out, "password=ghs_") || errs != "" {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out, errs)
	}
	if want := []string{"GET /repos/example-org/pages-test/installation", "POST /app/installations/7/access_tokens"}; !reflect.DeepEqual(seen, want) {
		t.Errorf("requests %v, want %v", seen, want)
	}
	if want := `{"permissions":{"contents":"write"},"repositories":["pages-test"]}`; strings.TrimSpace(grant) != want {
		t.Errorf("token request %s, want %s", grant, want)
	}
	refuse = true
	if code, out, errs := call(); code != 1 || out != "" || strings.Contains(errs, "pages-test") || strings.Contains(errs, "example-org") {
		t.Errorf("a refused lookup: code %d, stdout %q, stderr %q", code, out, errs)
	}
}

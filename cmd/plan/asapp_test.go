package main

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
)

const appToken = "made-up-token"

// appStub is a local GitHub and the machine `as-app` runs on: it records each request and each start.
type appStub struct {
	env     env
	keyFile string
	errs    bytes.Buffer
	mu      sync.Mutex // the handler writes asked and grant
	asked   []string
	grant   map[string]any
	refuse  map[string]string // path -> the body of a 401 there
	starts  [][]string        // the program and its arguments
	environ []string          // the last start's
	before  string            // what stderr held at that start
	code    int
	failure error
}

func newAppStub(t *testing.T) *appStub {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	s := &appStub{keyFile: filepath.Join(t.TempDir(), "app.pem"), refuse: map[string]string{}}
	if err := os.WriteFile(s.keyFile, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), 0o600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.asked = append(s.asked, r.URL.Path)
		if body, ok := s.refuse[r.URL.Path]; ok {
			http.Error(w, body, http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/repos/o/r/installation":
			fmt.Fprint(w, `{"id":7}`)
		case "/app/installations/7/access_tokens":
			json.NewDecoder(r.Body).Decode(&s.grant)
			fmt.Fprintf(w, `{"token":%q,"expires_at":"2999-01-01T00:00:00Z"}`, appToken)
		case "/app":
			fmt.Fprint(w, `{"slug":"app-one"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	s.env = env{
		cwd: t.TempDir(), home: t.TempDir(), goos: runtime.GOOS, api: server.URL,
		environ: []string{"GITHUB_AGENT_CLIENT_ID=cid-made-up", "GITHUB_AGENT_APP_KEY_FILE=" + s.keyFile, "GITHUB_OWNER_LOGIN=owner-x"},
		stdin:   strings.NewReader(""), stdout: &bytes.Buffer{}, stderr: &s.errs,
		lookPath: func(name string) (string, error) {
			if name == "absent" {
				return "", errors.New("not found")
			}
			return "/bin/" + name, nil
		},
		start: func(program string, args, environ []string) (int, error) {
			s.starts = append(s.starts, append([]string{program}, args...))
			s.environ, s.before = environ, s.errs.String()
			return s.code, s.failure
		},
	}
	return s
}

func (s *appStub) run(args ...string) int {
	s.errs.Reset()
	code := run(append([]string{"as-app"}, args...), s.env)
	s.mu.Lock() // every handler that wrote has finished
	defer s.mu.Unlock()
	return code
}

func TestAsAppRunsTheProgramAsTheAppWithNoneOfTheCallersSignIn(t *testing.T) {
	s := newAppStub(t)
	s.env.goos, s.code = "windows", 7
	// The key file has one value in both spellings: on Windows they are one variable, which the lookup reads.
	s.env.environ = append(s.env.environ, "gh_token=old", "Gh_Token=old", "GH_TOKEN=old", "github_token=old", "GitHub_Token=old",
		"gh_repo=old/old", "Gh_Host=ghe.example", "gh_enterprise_token=old", "GitHub_Enterprise_Token=old", "Github_Agent_App_Key_File="+s.keyFile, "KEPT=1", `=C:=C:\x`)
	defaults := map[string]string{"pull_requests": "write", "issues": "write", "contents": "read", "metadata": "read"}
	code := s.run("--repo", "o/r", "--allow", "contents=write", "--allow", "actions=read", "--allow", "issues=read", "--", "gh", "pr", "--repo", "x", "--", "y")
	line := "plan as-app: running as app-one[bot] on o/r\n"
	if code != 7 || s.before != line || s.errs.String() != line {
		t.Fatalf("code %d, stderr before the start %q, after %q", code, s.before, s.errs.String())
	}
	if want := [][]string{{"/bin/gh", "pr", "--repo", "x", "--", "y"}}; !reflect.DeepEqual(s.starts, want) {
		t.Errorf("started %q", s.starts)
	}
	want := []string{"GITHUB_AGENT_CLIENT_ID=cid-made-up", "GITHUB_OWNER_LOGIN=owner-x", "KEPT=1", `=C:=C:\x`,
		"GH_TOKEN=" + appToken, "GITHUB_TOKEN=" + appToken, "GH_REPO=o/r", "GH_HOST=github.com"}
	if !slices.Equal(s.environ, want) {
		t.Errorf("environment %q", s.environ)
	}
	grant := map[string]any{"repositories": []any{"r"}, "permissions": map[string]any{
		"pull_requests": "write", "issues": "write", "contents": "write", "metadata": "read", "actions": "read"}}
	if !reflect.DeepEqual(s.grant, grant) {
		t.Errorf("asked for %v", s.grant)
	}
	if !reflect.DeepEqual(map[string]string(githubapp.ReadWrite), defaults) {
		t.Errorf("--allow changed the shared permissions: %v", githubapp.ReadWrite)
	}
}

func TestAsAppRefusesAnAppThatIsNotTheIdentitysBeforeAskingGitHub(t *testing.T) {
	s := newAppStub(t)
	folder, err := machinedir.System{GOOS: runtime.GOOS, Getenv: machinedir.Lookup(runtime.GOOS, nil), Home: func() (string, error) { return s.env.home, nil }}.Secrets()
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(folder, 0o755)
	os.WriteFile(filepath.Join(folder, "settings.one.env"), []byte("GITHUB_AGENT_CLIENT_ID=cid-of-one\n"), 0o600)
	s.env.environ = append(s.env.environ, "FOMO_IDENTITY=one")
	code := s.run("--repo", "o/r", "--", "gh")
	if errs := s.errs.String(); code != 1 || !strings.HasPrefix(errs, "plan as-app: ") || !strings.Contains(errs, "identity one") ||
		strings.Contains(errs, "running as") || len(s.asked) != 0 || len(s.starts) != 0 {
		t.Errorf("code %d, stderr %q, asked %v, started %v", code, errs, s.asked, s.starts)
	}
}

func TestAsAppAsksNothingForAWrongCommandLineOrAMissingProgram(t *testing.T) {
	s := newAppStub(t)
	cases := [][]string{
		{"--", "gh"}, {"--repo", "o", "--", "gh"}, {"--repo", "o/..", "--", "gh"}, {"--repo", "o/r"}, {"--repo", "o/r", "--"},
		{"--repo", "o/r", "gh"}, {"--repo", "o/r", "gh", "--", "x"}, {"--nope", "--", "gh"},
		{"--repo", "o/r", "--allow", "contents", "--", "gh"}, {"--repo", "o/r", "--allow", "contents=all", "--", "gh"},
		{"--repo", "o/r", "--allow", "=write", "--", "gh"},
	}
	for _, args := range cases {
		if code := s.run(args...); code != 2 || !strings.HasPrefix(s.errs.String(), "plan as-app: ") {
			t.Errorf("%q: code %d, stderr %q", args, code, s.errs.String())
		}
	}
	if code := s.run("--repo", "o/r", "--", "absent"); code != 1 || !strings.HasPrefix(s.errs.String(), "plan as-app: cannot start absent") ||
		strings.Contains(s.errs.String(), "running as") {
		t.Errorf("no program: code %d, stderr %q", code, s.errs.String())
	}
	if len(s.asked) != 0 || len(s.starts) != 0 {
		t.Errorf("asked %v, started %v", s.asked, s.starts)
	}
}

func TestAsAppFailuresShowNoTokenKeyPathOrClientID(t *testing.T) {
	cases := map[string]func(s *appStub){
		"the installation is refused": func(s *appStub) { s.refuse["/repos/o/r/installation"] = "no " + s.keyFile + " cid-made-up" },
		"the token is refused":        func(s *appStub) { s.refuse["/app/installations/7/access_tokens"] = "no cid-made-up" },
		"the App is not named":        func(s *appStub) { s.refuse["/app"] = "no " + appToken + " cid-made-up" },
		"the key file is gone":        func(s *appStub) { os.Remove(s.keyFile) },
		"the start fails":             func(s *appStub) { s.failure = errors.New("bad " + appToken + " " + s.keyFile) },
	}
	for name, set := range cases {
		s := newAppStub(t)
		set(s)
		code := s.run("--repo", "o/r", "--", "gh")
		errs := s.errs.String()
		if code != 1 || !strings.Contains(errs, "plan as-app: ") {
			t.Errorf("%s: code %d, stderr %q", name, code, errs)
		}
		if started := name == "the start fails"; strings.Contains(errs, "running as") != started || (len(s.starts) == 1) != started {
			t.Errorf("%s: stderr %q, started %v", name, errs, s.starts)
		}
		for _, secret := range []string{appToken, s.keyFile, "cid-made-up"} {
			if strings.Contains(errs, secret) {
				t.Errorf("%s: %q in %q", name, secret, errs)
			}
		}
	}
}

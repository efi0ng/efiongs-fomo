package target_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/target"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

const cloneCanary = "ghs_clone-canary-5c0a11"

// git runs git for real in dir (the test's own work with a repository) and returns what it printed.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=T", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// upstream is a repository owner/name served over HTTP by git's own http-backend, the way GitHub serves one. With a token it
// answers only a request that carries it as the password of a Basic login, as GitHub does for a private repository.
type upstream struct {
	url, work, bare string
	mu              sync.Mutex
	logins          []string
}

func newUpstream(t *testing.T, root, token string) *upstream {
	t.Helper()
	execPath, err := exec.Command("git", "--exec-path").Output()
	if err != nil {
		t.Skip("git is not installed here")
	}
	backend := filepath.Join(strings.TrimSpace(string(execPath)), "git-http-backend")
	if _, err := os.Stat(backend); err != nil {
		t.Skip("git-http-backend is not installed here")
	}
	u := &upstream{work: filepath.Join(root, "upstream-work")}
	bare := filepath.Join(root, "srv", "owner", "name.git")
	os.MkdirAll(u.work, 0o755)
	git(t, u.work, "init", "--quiet", "--initial-branch=main")
	os.WriteFile(filepath.Join(u.work, "README"), []byte("one\n"), 0o644)
	git(t, u.work, "add", "README")
	git(t, u.work, "commit", "--quiet", "-m", "one")
	u.bare = bare
	if out, err := exec.Command("git", "clone", "--quiet", "--bare", u.work, bare).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	handler := &cgi.Handler{Path: backend, Env: []string{"GIT_PROJECT_ROOT=" + filepath.Join(root, "srv"), "GIT_HTTP_EXPORT_ALL=1"}}
	s := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if token != "" {
			if _, pass, ok := r.BasicAuth(); !ok || pass != token {
				rw.Header().Set("WWW-Authenticate", `Basic realm="git"`)
				http.Error(rw, "login needed", http.StatusUnauthorized)
				return
			}
			u.mu.Lock()
			u.logins = append(u.logins, r.URL.Path)
			u.mu.Unlock()
		}
		handler.ServeHTTP(rw, r)
	}))
	t.Cleanup(s.Close)
	u.url = s.URL
	return u
}

// push adds a commit upstream.
func (u *upstream) push(t *testing.T, file, text string) {
	t.Helper()
	os.WriteFile(filepath.Join(u.work, file), []byte(text), 0o644)
	git(t, u.work, "add", file)
	git(t, u.work, "commit", "--quiet", "-m", "change "+file)
	git(t, u.work, "push", "--quiet", u.bare, "main")
}

// Claim 7: the token for the first clone reaches git only as the script's input, read into the environment of the one command that
// needs it. It is in no command line the target was sent, none git was started with (GIT_TRACE), no output, error or message, and
// no git configuration, global or the clone's; and the clone worked with it, which the server's log shows.
func TestACloneTokenIsInNoCommandLineOutputErrorOrGitConfiguration(t *testing.T) {
	forEachSystem(t, func(t *testing.T, a *account) {
		up := newUpstream(t, a.root, cloneCanary)
		trace := filepath.Join(a.root, "git-trace.log")
		t.Setenv("GIT_TRACE", trace)
		dir := filepath.Join(a.root, "work", "name")
		q := target.CloneRequest{Run: a.remote, Windows: a.windows, Repo: "owner/name", Dir: dir, BaseURL: up.url, Token: cloneCanary}
		line, err := target.Clone(context.Background(), q)
		if err != nil || !strings.Contains(line, "cloned") {
			t.Fatalf("%q, %v", line, err)
		}
		if len(up.logins) == 0 {
			t.Error("the server never saw the token: the clone was not made with it")
		}
		texts := map[string]string{"line": line}
		for i, c := range a.srv.Commands() {
			texts["command "+string(rune('a'+i))] = c.Line + "\n" + script(c.Line)
		}
		for name, path := range map[string]string{"trace": trace, "global config": os.Getenv("GIT_CONFIG_GLOBAL"), "clone config": filepath.Join(dir, ".git", "config")} {
			data, _ := os.ReadFile(path)
			texts[name] = string(data)
		}
		for name, text := range texts {
			if strings.Contains(text, cloneCanary) {
				t.Errorf("%s holds the token", name)
			}
		}
		withToken := 0
		for _, c := range a.srv.Commands() {
			if strings.Contains(c.Stdin, cloneCanary) {
				withToken++
			}
		}
		if withToken == 0 {
			t.Error("the token was not the command's input")
		}

		bad := q
		bad.Token, bad.Dir = "wrong-"+cloneCanary, filepath.Join(a.root, "work", "other")
		_, err = target.Clone(context.Background(), bad)
		if err == nil || strings.Contains(err.Error(), "wrong-"+cloneCanary) {
			t.Errorf("a refused token's error: %v", err)
		}
	})
}

// Claim 8: an existing clone is moved forward only on its default branch with no local change; on another branch, with a change
// of the user's (a tracked file or a new one) or with commits of its own it is left exactly as it is, with one line saying why.
func TestAnExistingCloneWithLocalWorkOrOnAnotherBranchIsLeftAsItIs(t *testing.T) {
	forEachSystem(t, func(t *testing.T, a *account) {
		up := newUpstream(t, a.root, "")
		dir := filepath.Join(a.root, "work", "name")
		q := target.CloneRequest{Run: a.remote, Windows: a.windows, Repo: "owner/name", Dir: dir, BaseURL: up.url}
		run := func() string {
			t.Helper()
			line, err := target.Clone(context.Background(), q)
			if err != nil {
				t.Fatal(err)
			}
			return line
		}
		if line := run(); !strings.Contains(line, "cloned") {
			t.Fatal(line)
		}
		if line := run(); !strings.Contains(line, "up to date") {
			t.Errorf("nothing new upstream: %q", line)
		}
		up.push(t, "two", "two\n")
		head := git(t, dir, "rev-parse", "HEAD")
		if line := run(); !strings.Contains(line, "moved forward") || git(t, dir, "rev-parse", "HEAD") == head {
			t.Errorf("a clean clone behind: %q", line)
		}

		// Each case: the state the user left, the words of the one line, and the proof that nothing changed.
		for _, c := range []struct {
			name, why string
			leave     func()
		}{
			{"a changed tracked file", "local changes", func() { os.WriteFile(filepath.Join(dir, "README"), []byte("mine\n"), 0o644) }},
			{"a new file", "local changes", func() { os.WriteFile(filepath.Join(dir, "notes"), []byte("mine\n"), 0o644) }},
			{"another branch", "it is on feature, the default branch is main", func() { git(t, dir, "checkout", "--quiet", "-b", "feature") }},
			{"a commit of its own", "commits origin does not", func() {
				os.WriteFile(filepath.Join(dir, "own"), []byte("mine\n"), 0o644)
				git(t, dir, "add", "own")
				git(t, dir, "commit", "--quiet", "-m", "own")
			}},
		} {
			git(t, dir, "reset", "--quiet", "--hard", "origin/main")
			git(t, dir, "clean", "--quiet", "-fd")
			git(t, dir, "checkout", "--quiet", "main")
			up.push(t, "file-"+strings.ReplaceAll(c.name, " ", "-"), "x\n")
			c.leave()
			state := func() string {
				return git(t, dir, "status", "--porcelain") + "|" + git(t, dir, "rev-parse", "HEAD") + "|" + git(t, dir, "symbolic-ref", "--short", "HEAD")
			}
			before := state()
			line := run()
			if !strings.Contains(line, "left as it is") || !strings.Contains(line, c.why) || strings.Contains(line, "\n") {
				t.Errorf("%s: %q", c.name, line)
			}
			if after := state(); after != before {
				t.Errorf("%s: the clone changed from %q to %q", c.name, before, after)
			}
		}
		if data, _ := os.ReadFile(filepath.Join(dir, "own")); string(data) != "mine\n" {
			t.Errorf("the user's commit's file: %q", data)
		}
	})
}

// A fake Factory program that answers git's credential request, as `plan credential` does once the App's settings are in place.
func fakeFomo(t *testing.T, clone string) {
	t.Helper()
	name, body := "fomo", "#!/bin/sh\ncat >/dev/null\necho username=x-access-token\necho password=from-the-factory-helper\n"
	if err := os.MkdirAll(filepath.Join(clone, ".fomo-bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(clone, ".fomo-bin", name), []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// Claim 9: the sign-in replaces the machine's helper with the Factory's own from the first clone that has .fomo-bin/fomo, sets
// useHttpPath and never an identity; it is the same on a second run (nothing changed) and whichever clones lack the program; with
// no clone that has it, only the machine's helper is cleared and one line says so.
func TestTheGitSignInReplacesTheMachinesHelperAndSetsNoIdentity(t *testing.T) {
	forEachSystem(t, func(t *testing.T, a *account) {
		global := os.Getenv("GIT_CONFIG_GLOBAL")
		git(t, a.root, "config", "--file", global, "credential.helper", `!f() { echo username=machine; echo password=the-machines-helper; }; f`)
		git(t, a.root, "config", "--file", global, "--add", githubapp.CredentialKey, "!old-helper")
		bare, withFomo := filepath.Join(a.root, "a"), filepath.Join(a.root, "b")
		fakeFomo(t, withFomo)
		os.MkdirAll(bare, 0o755)
		q := target.SignInRequest{Run: a.remote, Windows: a.windows, Clones: []string{bare, withFomo, filepath.Join(a.root, "c")}}
		lines, err := target.SignIn(context.Background(), q)
		if err != nil || len(lines) != 1 || !strings.Contains(lines[0], "plan credential from "+withFomo) {
			t.Fatalf("%q, %v", lines, err)
		}
		cfg := func(args ...string) string {
			out, _ := exec.Command("git", append([]string{"config", "--file", global}, args...)...).Output()
			return string(out)
		}
		helpers := strings.Split(strings.TrimSuffix(cfg("--get-all", githubapp.CredentialKey), "\n"), "\n")
		slash := filepath.ToSlash(withFomo)
		if len(helpers) != 2 || helpers[0] != "" || helpers[1] != githubapp.HelperCommand(slash+"/.fomo-bin/fomo", slash) {
			t.Errorf("the helper lines: %q", helpers)
		}
		if cfg("--get", "credential.useHttpPath") != "true\n" || cfg("--get", "user.name") != "" || cfg("--get", "user.email") != "" {
			t.Errorf("useHttpPath %q, name %q, email %q", cfg("--get", "credential.useHttpPath"), cfg("--get", "user.name"), cfg("--get", "user.email"))
		}
		// What git itself would use for github.com: the machine's helper is gone, the Factory's answers.
		ask := exec.Command("git", "credential", "fill")
		ask.Stdin = strings.NewReader("protocol=https\nhost=github.com\npath=owner/name.git\n\n")
		ask.Env, ask.Dir = append(os.Environ(), "GIT_TERMINAL_PROMPT=0"), a.root // outside this repository, whose own configuration names a helper
		if out, err := ask.CombinedOutput(); err != nil || !strings.Contains(string(out), "password=from-the-factory-helper") || strings.Contains(string(out), "the-machines-helper") {
			t.Errorf("git credential fill: %v: %s", err, out)
		}

		before, _ := os.ReadFile(global)
		lines, err = target.SignIn(context.Background(), q)
		if after, _ := os.ReadFile(global); err != nil || len(lines) != 1 || !strings.Contains(lines[0], "nothing changed") || string(after) != string(before) {
			t.Errorf("a second run: %q, %v", lines, err)
		}

		none := target.SignInRequest{Run: a.remote, Windows: a.windows, Clones: []string{bare}}
		lines, err = target.SignIn(context.Background(), none)
		if err != nil || len(lines) != 1 || !strings.Contains(lines[0], "no clone has .fomo-bin/fomo") {
			t.Errorf("no clone has it: %q, %v", lines, err)
		}
		if got := cfg("--get-all", githubapp.CredentialKey); got != "\n" {
			t.Errorf("the helper lines with none to set: %q", got)
		}
	})
}

// The first clone's token is read-only for the one repository, made from the caller's App settings; with none, the clone is anonymous.
func TestTheCloneTokenIsReadOnlyForOneRepositoryAndAnonymousWithoutSettings(t *testing.T) {
	var mu sync.Mutex
	var asked map[string]any
	api := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/repos/owner/name/installation":
			rw.Write([]byte(`{"id":7}`))
		case r.Method == "POST" && r.URL.Path == "/app/installations/7/access_tokens":
			mu.Lock()
			json.NewDecoder(r.Body).Decode(&asked)
			mu.Unlock()
			rw.Write([]byte(`{"token":"` + cloneCanary + `","expires_at":"2099-01-01T00:00:00Z"}`))
		default:
			http.NotFound(rw, r)
		}
	}))
	defer api.Close()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(t.TempDir(), "app.pem")
	os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}), 0o600)
	token, err := target.MintCloneToken(context.Background(), &githubapp.Settings{ClientID: "Iv1.fake", KeyFile: keyFile, OwnerLogin: "o"}, "owner/name", api.URL)
	if err != nil || token != cloneCanary {
		t.Fatalf("%q, %v", token, err)
	}
	perms, _ := asked["permissions"].(map[string]any)
	repos, _ := asked["repositories"].([]any)
	if len(perms) != 2 || perms["contents"] != "read" || perms["metadata"] != "read" || len(repos) != 1 || repos[0] != "name" {
		t.Errorf("the token was asked for %v", asked)
	}
	if token, err := target.MintCloneToken(context.Background(), nil, "owner/name", api.URL); token != "" || err != nil {
		t.Errorf("no settings: %q, %v", token, err)
	}
}

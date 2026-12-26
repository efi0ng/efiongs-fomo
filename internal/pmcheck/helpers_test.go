package pmcheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/efi0ng/efiongs-fomo/internal/fmplace"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestMain doubles as a child program for the runner's time-limit test: started with PMCHECK_TEST_CHILD it holds the
// output open beyond its own life, as a program does that leaves a helper running.
func TestMain(m *testing.M) {
	switch os.Getenv("PMCHECK_TEST_CHILD") {
	case "parent":
		helper := exec.Command(os.Args[0])
		helper.Env = append(os.Environ(), "PMCHECK_TEST_CHILD=writer")
		helper.Stdout = os.Stdout
		if helper.Start() != nil {
			os.Exit(1)
		}
		time.Sleep(time.Minute)
		os.Exit(0)
	case "writer":
		for { // ends when the output closes
			if _, err := os.Stdout.WriteString("x"); err != nil {
				os.Exit(0)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	os.Exit(m.Run())
}

// script stands in for the programs: each command line has an answer. A line "<dir>|<command>" answers in one folder only.
// A command with no answer fails as a missing program, so a call the test did not expect shows as a FAILED line.
type script struct {
	mu      sync.Mutex
	answers map[string]Result
	calls   []string
}

func (s *script) Run(_ context.Context, c Call) Result {
	argv := append([]string{}, c.Argv...)
	if filepath.Base(filepath.Dir(argv[0])) == ".fomo-bin" {
		argv[0] = "fomo" // the launcher, whichever file name the system gives it
	}
	line := strings.Join(argv, " ")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, line)
	if r, ok := s.answers[c.Dir+"|"+line]; ok {
		return r
	}
	if r, ok := s.answers[line]; ok {
		return r
	}
	return Result{Code: -1, Err: errors.New("executable file not found in $PATH")}
}

func (s *script) ran(prefix string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.calls {
		if strings.Contains(c, prefix) {
			return true
		}
	}
	return false
}

func out(text string) Result { return Result{Stdout: text} }

// product is a made-up checkout on disk with its factory.toml.
func product(t *testing.T, name, factory string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if factory != "" {
		if err := os.WriteFile(filepath.Join(dir, "factory.toml"), []byte(factory), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const plainFactory = "linear_team = \"ABC\"\n" + plainRest

func labelled(label string) string {
	return "linear_team = \"ABC\"\nlinear_label = \"" + label + "\"\n" + plainRest
}

const plainRest = "\n[plan]\nbase = \"main\"\nworktrees = \"../x\"\n[[plan.submit]]\nrun = [\"true\"]\n"

// rig is a scratch home with a pm.toml naming the products, and the deps over a script.
type rig struct {
	home string
	sh   *script
	deps Deps
}

func newRig(t *testing.T, toml string) *rig {
	t.Helper()
	home := t.TempDir()
	dir := fmplace.Dir(home)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pm.toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	sh := &script{answers: map[string]Result{}}
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	return &rig{home: home, sh: sh, deps: Deps{Run: sh, Home: home, Env: []string{}, Now: func() time.Time { return now }}}
}

// settingsToml is a pm.toml over the given products with login_from the first of them; paths use forward slashes, which
// every system reads.
func settingsToml(login string, products ...string) string {
	quoted := make([]string, len(products))
	for i, p := range products {
		quoted[i] = fmt.Sprintf("%q", filepath.ToSlash(p))
	}
	return fmt.Sprintf("login_from = %q\nproducts = [%s]\n", filepath.ToSlash(login), strings.Join(quoted, ", "))
}

func (r *rig) check(t *testing.T) string {
	t.Helper()
	text, err := Check(context.Background(), r.deps)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	return text
}

// remote answers `git remote get-url origin` in dir for a made-up repository.
func (r *rig) remote(dir, repo string) {
	r.sh.answers[dir+"|git remote get-url origin"] = out("https://example.test/" + repo + ".git\n")
}

// linearServer is a stand-in Linear: answer gets each request's filter and cursor. It returns the address for
// LINEAR_API_URL and the filters it saw, one per request.
func linearServer(t *testing.T, answer func(filter map[string]any, after string) string) (string, func() []map[string]any) {
	t.Helper()
	var mu sync.Mutex
	var seen []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		var q struct {
			Variables struct {
				Filter map[string]any `json:"filter"`
				After  string         `json:"after"`
			} `json:"variables"`
		}
		_ = json.Unmarshal(body, &q)
		mu.Lock()
		seen = append(seen, q.Variables.Filter)
		mu.Unlock()
		_, _ = io.WriteString(w, answer(q.Variables.Filter, q.Variables.After))
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/graphql", func() []map[string]any {
		mu.Lock()
		defer mu.Unlock()
		return append([]map[string]any{}, seen...)
	}
}

// page is a Linear reply of issues ("KEY|Status|Title"), with a next page when cursor is not empty.
func page(cursor string, issues ...string) string {
	var nodes []string
	for _, s := range issues {
		f := strings.SplitN(s, "|", 3)
		nodes = append(nodes, fmt.Sprintf(`{"identifier":%q,"title":%q,"state":{"name":%q},"labels":{"nodes":[]},"projectMilestone":null}`, f[0], f[2], f[1]))
	}
	return fmt.Sprintf(`{"data":{"issues":{"nodes":[%s],"pageInfo":{"hasNextPage":%t,"endCursor":%q}}}}`, strings.Join(nodes, ","), cursor != "", cursor)
}

// section is the lines under one heading ("" when it is not there).
func section(text, heading string) []string {
	var lines []string
	in := false
	for _, l := range strings.Split(strings.TrimSpace(text), "\n") {
		switch {
		case l == "== "+heading:
			in = true
		case strings.HasPrefix(l, "== "):
			in = false
		case in:
			lines = append(lines, l)
		}
	}
	return lines
}

func equal(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s:\n got  %q\n want %q", what, got, want)
	}
}

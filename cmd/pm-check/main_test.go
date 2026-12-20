package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/pmcheck"
)

// Claim 11: the --version line ends with the suite's tag (here "(devel)", as under go test).
func TestVersionLineEndsWithTheSuite(t *testing.T) {
	var out, errs bytes.Buffer
	if code := run(context.Background(), []string{"--version"}, &out, &errs, pmcheck.Deps{}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got := out.String(); got != "pm-check v"+Version+" (efiongs-fomo (devel))\n" {
		t.Errorf("got %q", got)
	}
}

// chatty answers every program with success, and writes progress and warnings to stderr as real programs do.
type chatty map[string]string

func (c chatty) Run(_ context.Context, call pmcheck.Call) pmcheck.Result {
	line := strings.Join(call.Argv, " ")
	for prefix, stdout := range c {
		if strings.HasPrefix(line, prefix) {
			return pmcheck.Result{Stdout: stdout, Stderr: "progress: 50%\nwarning: something\n"}
		}
	}
	return pmcheck.Result{Stderr: "unexpected " + line}
}

// Claim 13: nothing but the parts reaches stdout, and nothing reaches stderr, when the programs write progress and
// warnings to stderr and succeed. The arguments are only --help and --version; claim 7's exit 2 prints no part.
func TestOnlyThePartsReachTheOutput(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "widgets")
	pm := filepath.Join(home, ".config", "efiongs-fomo", "pm")
	for _, d := range []string{dir, pm} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	factory := "[plan]\nbase = \"main\"\n"
	if err := os.WriteFile(filepath.Join(dir, "factory.toml"), []byte("linear_team = \"ABC\"\n"+factory), 0o644); err != nil {
		t.Fatal(err)
	}
	settings := "login_from = \"" + filepath.ToSlash(dir) + "\"\nproducts = [\"" + filepath.ToSlash(dir) + "\"]\n"
	if err := os.WriteFile(filepath.Join(pm, "pm.toml"), []byte(settings), 0o644); err != nil {
		t.Fatal(err)
	}
	linear := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":{"issues":{"nodes":[],"pageInfo":{"hasNextPage":false,"endCursor":""}}}}`))
	}))
	defer linear.Close()
	deps := pmcheck.Deps{Home: home, Now: time.Now, Env: []string{"LINEAR_API_URL=" + linear.URL},
		Run: chatty{"git remote": "https://example.test/acme/widgets.git\n", "git fetch": "", "git log": "abc1234 first\n",
			"gh run list": "[]", "gh pr list": "[]"}}

	var out, errs bytes.Buffer
	if code := run(context.Background(), nil, &out, &errs, deps); code != 0 {
		t.Fatalf("exit %d: %s", code, errs.String())
	}
	if want := "== sessions\nnot in a Herdr terminal\n== acme/widgets main\nabc1234 first\n"; out.String() != want {
		t.Errorf("stdout %q, want %q", out.String(), want)
	}
	if errs.Len() != 0 {
		t.Errorf("stderr %q", errs.String())
	}

	out.Reset()
	deps.Home = t.TempDir()
	if code := run(context.Background(), nil, &out, &errs, deps); code != 2 || out.Len() != 0 || !strings.Contains(errs.String(), "there is no settings file") {
		t.Errorf("no settings: exit %d, stdout %q, stderr %q", code, out.String(), errs.String())
	}
	errs.Reset()
	if code := run(context.Background(), []string{"--products", "x"}, &out, &errs, deps); code != 2 || out.Len() != 0 || errs.Len() == 0 {
		t.Errorf("an option: exit %d, stdout %q, stderr %q", code, out.String(), errs.String())
	}

	// Claim 7 at the exit code: an unknown key and a missing needed key also exit 2 and print no part.
	for name, toml := range map[string]string{
		"unknown key": settings + "colour = \"red\"\n",
		"missing key": "products = [\"" + filepath.ToSlash(dir) + "\"]\n",
	} {
		if err := os.WriteFile(filepath.Join(pm, "pm.toml"), []byte(toml), 0o644); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		errs.Reset()
		deps.Home = home
		if code := run(context.Background(), nil, &out, &errs, deps); code != 2 || out.Len() != 0 || errs.Len() == 0 {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", name, code, out.String(), errs.String())
		}
	}

	// --help and --version stand alone: with anything after them it is a wrong command line.
	for _, args := range [][]string{{"--help", "x"}, {"--version", "--help"}} {
		out.Reset()
		errs.Reset()
		if code := run(context.Background(), args, &out, &errs, pmcheck.Deps{}); code != 2 || out.Len() != 0 || !strings.Contains(errs.String(), "usage:") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out.String(), errs.String())
		}
	}
}

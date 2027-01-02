package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/start"
)

// A product's default branch is read from its repository when a start names none, and its files are those at that
// branch's tip.
func TestAProductsDefaultBranchIsReadFromItsRepository(t *testing.T) {
	repo := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@example.test"}, args...)...)
		cmd.Env = append(cmd.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	run("checkout", "-q", "-b", "trunk")
	for name, text := range map[string]string{"factory.toml": "f = 1\n", "box.toml": "s = 1\n"} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run("add", ".")
	run("commit", "-q", "-m", "seed")

	source, err := readProduct(context.Background(), start.ProductQuery{URL: repo, Settings: "box.toml"})
	if err != nil {
		t.Fatal(err)
	}
	if source.Ref != "trunk" || source.FactoryToml != "f = 1\n" || source.Settings != "s = 1\n" {
		t.Errorf("read %+v", source)
	}
}

// git runs the line through a shell, which takes its own quotes away: ssh must still find quotes round a path with a space.
func TestTheProductReadsKnownHostsPathKeepsItsQuotesThroughTheShell(t *testing.T) {
	want := `-o StrictHostKeyChecking=yes -o 'UserKnownHostsFile="/a b/known_hosts"'`
	if got := productSSH("/keys/k", "/a b/known_hosts"); !strings.HasSuffix(got, want) {
		t.Errorf("%s does not end with %s", got, want)
	}
}

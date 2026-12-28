package githooks_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/githooks/scan"
)

// The test binary, run under the name gitleaks, stands in where no real one is installed, and for the failures a real
// one cannot be made to give.
const (
	gitleaksMode    = "GITHOOKS_STANDIN_GITLEAKS" // "", "fails", "garbage", "null" or "git-error"
	gitleaksVersion = "GITHOOKS_STANDIN_VERSION"
	// Set where the real gitleaks must be tried (the Linux test job): a missing one fails, and nothing stands in.
	requireGitleaks = "FOMO_REQUIRE_GITLEAKS"
)

// fakeSecret is built at run time, so that this file holds nothing a secret scan finds.
func fakeSecret() string { return "gh" + "p_" + "aB3dE5gH7jK9mN1pQ3sT5vW7yZ9bD1fH3jL5" }

var haveGitleaks = sync.OnceValue(func() bool {
	_, err := scan.Scanner{LookPath: exec.LookPath}.Gitleaks()
	return err == nil
})

// useGitleaks leaves the real gitleaks on the path, or puts the stand-in there.
func useGitleaks(t *testing.T) {
	t.Helper()
	if haveGitleaks() {
		return
	}
	if os.Getenv(requireGitleaks) != "" {
		t.Fatalf("gitleaks %s or newer is not on the path, and %s is set", scan.MinGitleaks, requireGitleaks)
	}
	t.Setenv("PATH", filepath.Dir(standInGitleaksPath(t))+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// standInGitleaksPath is a copy of this test binary under gitleaks' name.
func standInGitleaksPath(t *testing.T) string {
	t.Helper()
	name := "gitleaks"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, selfBytes(t), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// standInGitleaks reads the same diff gitleaks would and finds the fake secret's shape in it. Its report and its
// errors quote the secret, as nothing the hooks print may.
func standInGitleaks(args []string) int {
	if args[0] == "version" {
		if v := os.Getenv(gitleaksVersion); v != "" {
			fmt.Println(v)
		} else {
			fmt.Println(scan.MinGitleaks)
		}
		return 0
	}
	switch os.Getenv(gitleaksMode) {
	case "fails":
		fmt.Fprintln(os.Stderr, "broke on", fakeSecret())
		return 1
	case "garbage":
		fmt.Println("<html>", fakeSecret())
		return 0
	case "null":
		fmt.Println("null")
		return 0
	case "git-error":
		fmt.Fprintln(os.Stderr, "ERR [git] fatal: bad object near", fakeSecret())
		fmt.Println("[]")
		return 0
	}
	git := []string{"diff", "--staged", "-U0"}
	if opts, ok := strings.CutPrefix(args[len(args)-1], "--log-opts="); ok {
		git = append([]string{"log", "-p", "-U0"}, strings.Fields(opts)...)
	}
	out, err := exec.Command("git", append([]string{"-c", "diff.noprefix=false"}, git...)...).Output()
	if err != nil {
		return 1
	}
	shape := regexp.MustCompile(`ghp_[0-9A-Za-z]{36}`)
	found := []map[string]string{}
	commit, file := "", ""
	for _, line := range strings.Split(string(out), "\n") {
		if id, ok := strings.CutPrefix(line, "commit "); ok {
			commit = strings.Fields(id)[0]
		}
		if name, ok := strings.CutPrefix(line, "+++ b/"); ok {
			file = strings.TrimRight(name, "\t")
		}
		if secret := shape.FindString(line); secret != "" && strings.HasPrefix(line, "+") {
			found = append(found, map[string]string{"RuleID": "github-pat", "File": file, "Commit": commit, "Secret": secret, "Match": line})
		}
	}
	_ = json.NewEncoder(os.Stdout).Encode(found)
	if len(found) > 0 {
		return 2
	}
	return 0
}

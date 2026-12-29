package config_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/review/config"
)

// opencodeRun runs the OpenCode part of the install of the Factory's settings c, then its check and report, in a real shell, on
// stand-ins for the work user's switch, the registry and npm. image is the pod's OpenCode version ("" for none), npm what the
// install does, before a script run first in the run's folder root.
func opencodeRun(t *testing.T, c config.Config, image, npm, before string) (install, check, report, root string, checked bool) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the commands are a pod's")
	}
	from := strings.Index(c.Commands.Install, `{ out="$(setpriv`)
	if from < 0 {
		t.Fatal("install has no OpenCode part")
	}
	dir := t.TempDir()
	root = filepath.Join(dir, "root")
	stand := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	imageNode := filepath.Join(dir, "image-node")
	stand(filepath.Join(imageNode, "bin/node"), "echo v24\n")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(imageNode, filepath.Join(root, "node")); err != nil {
		t.Fatal(err)
	}
	stand(filepath.Join(dir, "stand/setpriv"), `shift 3; exec "$@"`)
	stand(filepath.Join(dir, "stand/curl"), `[ "$NPM" != no-registry ] || { echo "curl: (28) Connection timed out" >&2; exit 28; }`)
	stand(filepath.Join(dir, "stand/npm"), `prefix=$REVIEW_ROOT/node
[ "$3" != --prefix ] || prefix=$4
[ "$NPM" != fail ] || { echo "npm error code ECONNRESET" >&2; exit 1; }
v=2.6.7; [ "$NPM" != wrong ] || v=0.0.1
status=0; [ "$NPM" != exits ] || status=1
mkdir -p "$prefix/bin"; printf '#!/bin/sh\necho "opencode v%s"\nexit %s\n' $v $status >"$prefix/bin/opencode"; chmod 755 "$prefix/bin/opencode"
`)
	if image != "" {
		stand(filepath.Join(dir, "stand/opencode"), "echo 'opencode v"+image+"'\n")
	}
	sh := func(script string) (string, bool) {
		cmd := exec.Command("bash", "-c", script)
		cmd.Env = []string{"PATH=" + root + "/node/bin:" + dir + "/stand:/usr/bin:/bin", "REVIEW_ROOT=" + root, "NPM=" + npm}
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return string(out), err == nil
	}
	if out, ok := sh(before); !ok {
		t.Fatal(out)
	}
	out, installed := sh(c.Commands.Install[from:])
	if entries, err := os.ReadDir(filepath.Join(imageNode, "bin")); err != nil || len(entries) != 1 {
		t.Errorf("image %q, npm %q: the install wrote into the image's Node: %v %v", image, npm, entries, err)
	}
	if !installed {
		return out, "", "", root, false
	}
	check, checked = sh(c.Commands.Check)
	report, _ = sh(c.Commands.Report)
	sources, _ := os.ReadFile(filepath.Join(root, "sources"))
	return out + string(sources), check, report, root, checked
}

// Claims: another image version, older or newer, is replaced by the wanted one; when that fails in any way the image's
// runs, check accepts it and report's first line names the version and the reason. An equal one needs no download.
func TestTheFactorysReviewInstallsTheWantedOpenCodeOrNamesTheOneItKept(t *testing.T) {
	c, err := config.Load("../../../review.toml")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []struct{ image, npm, first, source string }{
		{"2.6.7", "no-registry", "opencode v2.6.7", "from the image"},
		{"2.6.6", "", "opencode v2.6.7", "downloaded"},
		{"2.7.0", "", "opencode v2.6.7", "downloaded"},
		{"2.6.6", "no-registry", "opencode 2.6.6 kept: opencode 2.6.7 could not be installed: curl: (28) Connection timed out", ""},
		{"2.6.6", "fail", "opencode 2.6.6 kept: opencode 2.6.7 could not be installed: npm error code ECONNRESET", ""},
		{"2.6.6", "wrong", "opencode 2.6.6 kept: opencode 2.6.7 could not be installed: it did not finish", ""},
		{"2.6.6", "exits", "opencode 2.6.6 kept: opencode 2.6.7 could not be installed: it did not finish", ""}, // though it prints the pin
		{"", "", "opencode v2.6.7", "downloaded"},
	} {
		install, check, report, _, ok := opencodeRun(t, c, k.image, k.npm, "true")
		first, _, _ := strings.Cut(report, "\n")
		if !ok || !strings.HasPrefix(first, k.first) || !strings.Contains(install, k.source) {
			t.Errorf("image %s, npm %q: checked %v (%s), report starts %q, install %q", k.image, k.npm, ok, check, first, install)
		}
	}
}

// Claims: check refuses another version that install recorded no fallback for, whatever an earlier file says, and with no
// OpenCode on the pod a failed install stops the review.
func TestTheFactorysReviewRefusesAnUnrecordedVersionAndAPodLeftWithNone(t *testing.T) {
	c, err := config.Load("../../../review.toml")
	if err != nil {
		t.Fatal(err)
	}
	// a file naming another version than the one that runs: install replaces it, and check takes only the exact version
	stale := `echo "opencode 2.6.6 kept: opencode 2.6.7 could not be installed: stale" > "$REVIEW_ROOT/opencode-kept"`
	if _, _, report, _, ok := opencodeRun(t, c, "2.6.6", "", stale); !ok || strings.Contains(report, "stale") {
		t.Errorf("a stale file stays: %v %q", ok, report)
	}
	for _, kept := range []string{"", "opencode 2.6.5 kept: opencode 2.6.7 could not be installed: x"} {
		dir := t.TempDir()
		for name, text := range map[string]string{"setpriv": `shift 3; exec "$@"`, "opencode": "echo 'opencode v2.6.6'"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+text+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if kept != "" {
			if err := os.WriteFile(filepath.Join(dir, "opencode-kept"), []byte(kept+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("bash", "-c", "set -o pipefail; "+c.Commands.Check)
		cmd.Env = []string{"PATH=" + dir + ":/usr/bin:/bin", "REVIEW_ROOT=" + dir}
		if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "2.6.6 is not the pinned 2.6.7") {
			t.Errorf("file %q: check passed or says %q", kept, out)
		}
	}
	for _, npm := range []string{"no-registry", "fail", "exits"} {
		if install, _, _, _, ok := opencodeRun(t, c, "", npm, "true"); ok || !strings.Contains(install, "Error: the download of @opencode/cli@2.6.7 failed") {
			t.Errorf("no OpenCode, npm %q: checked %v, %q", npm, ok, install)
		}
	}
}

// Claim: the shims the caretaker's setup makes in $REVIEW_ROOT/bin are there after install, whether OpenCode was downloaded or
// came from the image.
func TestTheFactorysCaretakerInstallLeavesSetupsShims(t *testing.T) {
	c, err := config.LoadSession("../../../caretaker-review.toml")
	if err != nil {
		t.Fatal(err)
	}
	shims := []string{"map-caretaker", "map-check"}
	for _, image := range []string{"", "2.6.7"} {
		install, check, _, root, ok := opencodeRun(t, c, image, "", `mkdir -p "$REVIEW_ROOT/bin" && touch "$REVIEW_ROOT/bin/map-caretaker" "$REVIEW_ROOT/bin/map-check"`)
		if !ok {
			t.Fatalf("image %q: install or check failed: %s%s", image, install, check)
		}
		for _, shim := range shims {
			if _, err := os.Stat(filepath.Join(root, "bin", shim)); err != nil {
				t.Errorf("image %q: the %s shim is gone after install: %v", image, shim, err)
			}
		}
	}
}

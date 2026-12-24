package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/agentpkg/agentpkgtest"
	"github.com/efi0ng/efiongs-fomo/internal/agentproject"
)

// hostSetup is a package repository with v1.0.0, v1.1.0 and v2.0.0, whose main holds the Factory's range ^1.0.0, and a
// project that asks for 2.0.0: the product's range excludes what the Factory's allows and the other way round.
func hostSetup(t *testing.T) (s setup, hostFile string) {
	t.Helper()
	s = newSetup(t, "[agents]\npackage = \"2.0.0\"\n",
		agentpkgtest.Commit{Tag: "v1.0.0", Files: release(nil)},
		agentpkgtest.Commit{Tag: "v1.1.0", Files: release(nil)},
		agentpkgtest.Commit{Tag: "v2.0.0", Files: release(map[string]string{"factory-range.toml": "package = \"^1.0.0\"\n"})})
	gitProject(t, s)
	hostFile = filepath.Join(t.TempDir(), "host.toml")
	s.e.hostFiles = []string{hostFile, filepath.Join(t.TempDir(), "machine", "host.toml")}
	return s, hostFile
}

// host runs a `host` command, which takes no --repo.
func (s setup) host(args ...string) (string, string, int) {
	var out, errs bytes.Buffer
	code := run(append([]string{"host"}, args...), &out, &errs, s.e)
	return out.String(), errs.String(), code
}

func (s setup) placedTag(t *testing.T) string {
	t.Helper()
	return strings.TrimSpace(strings.SplitN(s.fomoFile(t, "placed.json"), `"package": "`, 2)[1][:6])
}

// Claims 1, 4, 6 and "without the host file the project's range decides": a Factory host takes the highest release in the
// Factory's range whatever the project says, never the next major, and says where the range came from.
func TestInstallOnAFactoryHostTakesTheFactorysRangeNotTheProjects(t *testing.T) {
	s, hostFile := hostSetup(t)
	if out, errs, code := s.host("set"); code != 0 || !strings.Contains(out, hostFile) {
		t.Fatalf("host set: %d %s%s", code, out, errs)
	}
	out, errs, code := s.run("install")
	if code != 0 || !strings.Contains(out, "range: ^1.0.0, from the Factory's range on main of ") || !strings.Contains(out, "package: v1.1.0") || strings.Contains(out, "note: this host is held") {
		t.Fatalf("exit %d\n%s%s", code, out, errs)
	}

	os.Remove(hostFile)
	os.RemoveAll(s.fomo())
	out, errs, code = s.run("install")
	if code != 0 || strings.Contains(out, "range:") || !strings.Contains(out, "package: v2.0.0") {
		t.Fatalf("without the host file: exit %d\n%s%s", code, out, errs)
	}
}

// Claims 1 and 3: the host's own package wins over the Factory's range and the project's; held below the Factory's highest
// release it gets one note naming it, at its highest it gets none; a withdrawn or unmatched value fails naming file and value.
func TestInstallOnAHostWithItsOwnPackage(t *testing.T) {
	s, hostFile := hostSetup(t)
	s.host("set", "--package", "1.0.0")
	out, errs, code := s.run("install")
	if code != 0 || !strings.Contains(out, "package: v1.0.0") || strings.Count(out, "note: this host is held at v1.0.0 by "+hostFile) != 1 || !strings.Contains(out, "allows v1.1.0") {
		t.Fatalf("held host: exit %d\n%s%s", code, out, errs)
	}

	s.host("set", "--package", "~1.0.0")
	os.RemoveAll(s.fomo())
	out, _, code = s.run("install")
	if code != 0 || !strings.Contains(out, "package: v1.0.0") || !strings.Contains(out, "note: this host is held") {
		t.Fatalf("a range below the Factory's: exit %d\n%s", code, out)
	}
	s.host("set", "--package", ">=1.0.0")
	os.RemoveAll(s.fomo())
	out, _, code = s.run("install")
	if code != 0 || !strings.Contains(out, "package: v2.0.0") || strings.Contains(out, "note: this host is held") {
		t.Fatalf("a host at or above the Factory's highest release: exit %d\n%s", code, out)
	}

	for _, bad := range []string{"1.5.0", "^3.0.0"} {
		s.host("set", "--package", bad)
		os.RemoveAll(s.fomo())
		_, errs, code = s.run("install")
		if code != exitFailed || !strings.Contains(errs, hostFile) || !strings.Contains(errs, `"`+bad+`"`) || s.fomoExists() {
			t.Errorf("package %s: exit %d, stderr %q, want a refusal naming the file and the value, and nothing placed", bad, code, errs)
		}
	}
}

func (s setup) fomoExists() bool {
	_, err := os.Stat(s.fomo())
	return err == nil
}

// Claim 2 and 4: `host set` refuses what the resolver cannot read and writes nothing; --machine writes the other place;
// show names the file that holds.
func TestHostSetRefusesAValueTheResolverCannotReadAndShowNamesTheFile(t *testing.T) {
	s, hostFile := hostSetup(t)
	machine := s.e.hostFiles[1]
	for _, bad := range []string{"1.x", "main", "^1.2"} {
		if _, errs, code := s.host("set", "--package", bad); code != exitUsage || !strings.Contains(errs, bad) {
			t.Errorf("set %q: exit %d, stderr %q; want 2", bad, code, errs)
		}
	}
	if _, err := os.Stat(hostFile); err == nil {
		t.Error("a refused value wrote the host file")
	}
	if out, _, _ := s.host("show"); !strings.Contains(out, "not a Factory host") {
		t.Errorf("show with no file: %q", out)
	}
	if _, _, code := s.host("set", "--machine", "--package", "^1.0.0"); code != 0 {
		t.Fatal("set --machine failed")
	}
	if out, _, _ := s.host("show"); !strings.Contains(out, machine) || !strings.Contains(out, `"^1.0.0"`) {
		t.Errorf("show of the machine-wide file: %q", out)
	}
	s.host("set") // the user's file wins over the machine-wide one
	if out, _, _ := s.host("show"); !strings.Contains(out, hostFile) || !strings.Contains(out, "takes the Factory's range") {
		t.Errorf("show with both files: %q", out)
	}
	// --keep, a Factory set-up's call, leaves a choice the user already made and writes only where there is none.
	s.host("set", "--package", "1.2.3")
	if out, _, code := s.host("set", "--keep"); code != 0 || !strings.Contains(out, "host: kept ") {
		t.Errorf("set --keep over an own choice: %d %q", code, out)
	}
	if data, _ := os.ReadFile(hostFile); !strings.Contains(string(data), `package = "1.2.3"`) {
		t.Errorf("--keep replaced the user's own choice: %q", data)
	}
	// --keep also leaves a valid machine-wide choice alone, so no per-user file shadows it, and says which file holds.
	os.Remove(hostFile)
	if out, _, code := s.host("set", "--keep"); code != 0 || !strings.Contains(out, "host: kept "+machine) {
		t.Errorf("set --keep over a machine-wide choice: %d %q", code, out)
	}
	if _, err := os.Stat(hostFile); err == nil {
		t.Error("--keep wrote a user file that shadows the machine-wide choice")
	}
	// A file that does not parse stops --keep with its path and writes nothing.
	os.WriteFile(machine, []byte("package = [\n"), 0o644)
	if _, errs, code := s.host("set", "--keep"); code != exitFailed || !strings.Contains(errs, machine) {
		t.Errorf("set --keep over an unreadable file: %d %q", code, errs)
	}
	if _, err := os.Stat(hostFile); err == nil {
		t.Error("--keep wrote past an unreadable host file")
	}
	os.Remove(machine)
	if out, _, code := s.host("set", "--keep"); code != 0 || strings.Contains(out, "kept") {
		t.Errorf("set --keep with no file: %d %q", code, out)
	}
	if _, err := os.Stat(hostFile); err != nil {
		t.Error("--keep wrote nothing where there was no file")
	}
}

// Claims 1 and 5: `run` places again a tree outside the host's range (the one install last read), keeps one inside it, and
// looks nothing up for a tree that is inside.
func TestRunOnAFactoryHostReplacesATreeOutsideTheRangeAndKeepsOneInside(t *testing.T) {
	s, _ := hostSetup(t)
	st := &starts{}
	s.fakeLaunch(filepath.Join(s.project, agentproject.LockFile), st)
	if _, errs, code := s.run("install"); code != 0 { // no host file yet: the project's 2.0.0
		t.Fatal(errs)
	}
	if got := s.placedTag(t); got != "v2.0.0" {
		t.Fatalf("placed %s", got)
	}
	s.host("set")
	if _, errs, code := s.runCmd("claude"); code != 0 || s.placedTag(t) != "v2.0.0" || len(st.calls) != 1 {
		t.Fatalf("with no range read yet nothing is looked up: exit %d, %s, stderr %s", code, s.placedTag(t), errs)
	}
	os.WriteFile(filepath.Join(s.e.cache, "factory-range"), []byte("^1.0.0\n"), 0o644) // what an install on the host leaves
	if _, errs, code := s.runCmd("claude"); code != 0 || s.placedTag(t) != "v1.1.0" {
		t.Fatalf("a tree outside the range: exit %d, placed %s, stderr %s", code, s.placedTag(t), errs)
	}
	os.RemoveAll(s.repo)
	if _, errs, code := s.runCmd("claude"); code != 0 || s.placedTag(t) != "v1.1.0" || len(st.calls) != 3 {
		t.Errorf("a tree inside the range with no repository: exit %d, %s, stderr %s", code, s.placedTag(t), errs)
	}
}

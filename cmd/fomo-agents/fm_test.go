package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/agentpkg/agentpkgtest"
	"github.com/efi0ng/efiongs-fomo/internal/agentproject"
	"github.com/efi0ng/efiongs-fomo/internal/fmplace"
	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
)

// fmRelease is a package release with the Floor manager's skill and the Factory's range ^1.0.0.
func fmRelease() map[string]string {
	return release(map[string]string{"skills/" + fmSkill + "/SKILL.md": "the manager", "factory-range.toml": "package = \"^1.0.0\"\n"})
}

// fmRig is a machine with no Floor manager place yet, a package repository with v1.0.0, v1.1.0 and v2.0.0 (the Factory's
// range ^1.0.0), and a fake harness start that records what it was given.
type fmRig struct {
	setup
	place string
	bin   string // an absolute folder on every system, where the fake harnesses are found
	start *fmStartRecord
}

type fmStartRecord struct {
	program  string
	args     []string
	environ  []string
	dir      string
	starts   int
	shellEnv []string
}

func newFmRig(t *testing.T) *fmRig {
	t.Helper()
	s := newSetup(t, "", agentpkgtest.Commit{Tag: "v1.0.0", Files: fmRelease()}, agentpkgtest.Commit{Tag: "v1.1.0", Files: fmRelease()}, agentpkgtest.Commit{Tag: "v2.0.0", Files: fmRelease()})
	s.e.home = s.home
	s.e.lister = func(h string) ([]string, error) { return []string{fmModels[h]}, nil }
	rec := &fmStartRecord{shellEnv: []string{"KEEP=1"}}
	bin := filepath.Join(s.home, "bin")
	s.e.launch = launchEnv{
		lookPath: func(name string) (string, error) { return filepath.Join(bin, name), nil },
		chdir:    func(dir string) error { rec.dir = dir; return nil },
		start: func(program string, args, environ []string) (int, error) {
			rec.program, rec.args, rec.environ = program, args, environ
			rec.starts++
			return 0, nil
		},
	}
	return &fmRig{setup: s, place: fmplace.Dir(s.home), bin: bin, start: rec}
}

// fm runs `fomo-agents fm ...`; hints go after `--`.
func (r *fmRig) fm(args []string, hints ...string) (stdout, stderr string, code int) {
	r.e.launch.environ = r.start.shellEnv
	var out, errs bytes.Buffer
	line := append(slices.Clone(args), "--repo", r.repo)
	if len(hints) > 0 {
		line = append(line, "--")
		line = append(line, hints...)
	}
	code = run(append([]string{"fm"}, line...), &out, &errs, r.e)
	return out.String(), errs.String(), code
}

func (r *fmRig) write(t *testing.T, name, text string) {
	t.Helper()
	if err := os.MkdirAll(r.place, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.place, name), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (r *fmRig) placedPackage(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(r.place, ".fomo", "placed.json"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(strings.SplitN(string(data), `"package": "`, 2)[1][:6])
}

// release adds a tag to the repository's main as a later release.
func (r *fmRig) release(t *testing.T, tag string) {
	t.Helper()
	work := t.TempDir()
	gitIn(t, work, "clone", "-q", r.repo, "w")
	w := filepath.Join(work, "w")
	gitIn(t, w, "commit", "-q", "--allow-empty", "-m", tag)
	gitIn(t, w, "tag", tag)
	gitIn(t, w, "push", "-q", "origin", "HEAD:main", tag)
}

// Claim 1 (must catch): neither command changes pm.toml, page.md, notes.md or .env, whatever they hold; the place's
// factory.toml is the Factory's, rewritten when it was edited; a second setup with no new release changes no file.
func TestFmNeverChangesTheDevelopersFilesAndRewritesFactoryToml(t *testing.T) {
	r := newFmRig(t)
	mine := map[string]string{"pm.toml": "products = []\n", "page.md": "my page", "notes.md": "my notes", ".env": "FOMO_IDENTITY=agent-one\n"}
	for name, text := range mine {
		r.write(t, name, text)
	}
	same := func(when string) {
		t.Helper()
		for name, text := range mine {
			if got, _ := os.ReadFile(filepath.Join(r.place, name)); string(got) != text {
				t.Errorf("%s: %s is now %q", when, name, got)
			}
		}
	}
	if out, errs, code := r.fm([]string{"setup"}); code != 0 || strings.Contains(out, "start it from any folder") || !strings.Contains(out, "is not placed") {
		t.Fatalf("setup with no launcher to place: exit %d, it must say so and print no start line\n%s%s", code, out, errs)
	}
	same("after setup")
	if got, _ := os.ReadFile(filepath.Join(r.place, "opencode.json")); string(got) != fmOpenCodeJSON || len(agentproject.CheckProject(r.place)) != 0 {
		t.Errorf("opencode.json = %q, or the pointers OpenCode needs are missing: %q", got, agentproject.CheckProject(r.place))
	}
	if got, _ := os.ReadFile(filepath.Join(r.place, "factory.toml")); string(got) != fmFactoryToml("^1.0.0") {
		t.Errorf("factory.toml = %q", got)
	}
	// An edit of the Factory's file reaches the next start; the developer's files stay.
	r.write(t, "factory.toml", "[agents]\npackage = \"\"\n")
	if _, errs, code := r.fm([]string{"claude"}, "x"); code != 0 {
		t.Fatalf("start: exit %d %s", code, errs)
	}
	same("after a start")
	if got, _ := os.ReadFile(filepath.Join(r.place, "factory.toml")); string(got) != fmFactoryToml("^1.0.0") {
		t.Errorf("factory.toml after a start = %q", got)
	}
	before := snapshot(t, r.place)
	out, errs, code := r.fm([]string{"setup"})
	if code != 0 || !strings.Contains(out, "unchanged: ") || !maps(before, snapshot(t, r.place)) {
		t.Errorf("second setup: exit %d, a file changed or no 'unchanged'\n%s%s", code, out, errs)
	}
	same("after a second setup")
}

func maps(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// Claim 2 (must catch): the Factory's range ^1.0.0 gives v1.1.0 (v2.0.0 exists); a newer release in the range is taken at
// the next start, a newer major never.
func TestFmTakesTheHighestReleaseInTheFactorysRangeAtEveryStartNeverANewerMajor(t *testing.T) {
	r := newFmRig(t)
	if _, errs, code := r.fm([]string{"setup"}); code != 0 {
		t.Fatalf("setup: exit %d %s", code, errs)
	}
	if got := r.placedPackage(t); got != "v1.1.0" {
		t.Fatalf("setup placed %s, want v1.1.0", got)
	}
	r.release(t, "v1.2.0")
	r.release(t, "v2.0.1")
	if _, errs, code := r.fm([]string{"claude"}); code != 0 {
		t.Fatalf("start: exit %d %s", code, errs)
	}
	if got := r.placedPackage(t); got != "v1.2.0" {
		t.Errorf("the start placed %s, want v1.2.0 (v2.0.1 is outside the range)", got)
	}
}

// Claim 8: the code's model table is the Factory's own orchestrator models.
func TestFmModelsEqualTheFactorysOwn(t *testing.T) {
	cfg, err := agentconf.Load(filepath.Join("..", "..", "factory.toml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range agentconf.Harnesses {
		if cfg.Harness[h].Model != fmModels[h] {
			t.Errorf("%s: factory.toml has %q, the table %q", h, cfg.Harness[h].Model, fmModels[h])
		}
	}
	if len(fmModels) != len(agentconf.Harnesses) {
		t.Errorf("the table names %d harnesses, there are %d", len(fmModels), len(agentconf.Harnesses))
	}
}

// With no place, fm refuses, names the setup, starts nothing and makes nothing.
func TestFmRefusesWithNoPlace(t *testing.T) {
	r := newFmRig(t)
	out, errs, code := r.fm([]string{"claude"})
	if code != exitFailed || !strings.Contains(errs, "run fomo-agents fm setup") || out != "" || r.start.starts != 0 {
		t.Errorf("exit %d, stdout %q, stderr %q, starts %d", code, out, errs, r.start.starts)
	}
	if _, err := os.Stat(r.place); !errors.Is(err, os.ErrNotExist) {
		t.Error("a refused start made the place")
	}
}

// Claims 4 and 7: each harness starts in the place with the manager's skill invoked, the hints after it, and the place's
// orchestrator model; the folder moves before the start.
func TestFmStartsEachHarnessInThePlaceWithTheSkillInvoked(t *testing.T) {
	r := newFmRig(t)
	r.write(t, ".env", "FOMO_IDENTITY=agent-one\n")
	if _, errs, code := r.fm([]string{"setup"}); code != 0 {
		t.Fatalf("setup: exit %d %s", code, errs)
	}
	plugin := filepath.Join(r.place, ".fomo")
	for _, c := range []struct {
		harness string
		want    []string
	}{
		{"claude", []string{"--plugin-dir", plugin, "--model", fmModels["claude"], "/fomo:efiongs-fomo-pm look at FOMO-1"}},
		{"opencode", []string{"--prompt", "Load the skill efiongs-fomo-pm and follow it. look at FOMO-1"}},
	} {
		out, errs, code := r.fm([]string{c.harness}, "look", "at", "FOMO-1")
		if code != 0 || out != "" || strings.Contains(errs, "warning") {
			t.Fatalf("%s: exit %d, stdout %q, stderr %q", c.harness, code, out, errs)
		}
		if r.start.dir != r.place || r.start.program != filepath.Join(r.bin, c.harness) || !slices.Equal(r.start.args, c.want) {
			t.Errorf("%s: dir %q, program %q, args %q; want dir %q, args %q", c.harness, r.start.dir, r.start.program, r.start.args, r.place, c.want)
		}
	}
	if _, _, code := r.fm([]string{"claude"}); code != 0 || r.start.args[len(r.start.args)-1] != "/fomo:efiongs-fomo-pm" {
		t.Errorf("no hints: exit %d, args %q", code, r.start.args)
	}
}

// Claim 3 (must catch): FOMO_IDENTITY is gone from the harness's environment in every spelling Windows matches, silently;
// every other variable stays.
func TestFmClearsFomoIdentityInEverySpelling(t *testing.T) {
	r := newFmRig(t)
	r.write(t, ".env", "FOMO_IDENTITY=agent-one\n")
	if _, errs, code := r.fm([]string{"setup"}); code != 0 {
		t.Fatalf("setup: exit %d %s", code, errs)
	}
	for _, windows := range []bool{false, true} {
		r.e.launch.windows = windows
		r.start.shellEnv = []string{"KEEP=1", "FOMO_IDENTITY=agent-eva", "fomo_identity=agent-eva", "Fomo_Identity=agent-eva", "FOMO_IDENTITY_OTHER=1", "PATH=/bin"}
		_, errs, code := r.fm([]string{"claude"})
		if code != 0 || !slices.Equal(r.start.environ, []string{"KEEP=1", "FOMO_IDENTITY_OTHER=1", "PATH=/bin"}) {
			t.Errorf("windows=%v: exit %d, environment %q", windows, code, r.start.environ)
		}
		if strings.Contains(errs, "FOMO_IDENTITY") || strings.Contains(errs, "agent-") {
			t.Errorf("windows=%v: the clearing was not silent: %q", windows, errs)
		}
	}
}

// Claim 5: a place whose .env sets no identity starts with one warning that names the file and shows no value.
func TestFmWarnsOnceOfAPlaceWithNoIdentityAndShowsNoValue(t *testing.T) {
	r := newFmRig(t)
	r.write(t, ".env", "OTHER=hunter2\n")
	// An identity in the Factory's base folder is not the place's own: the warning stands.
	base, err := machinedir.System{GOOS: runtime.GOOS, Getenv: func(string) string { return "" }, Home: func() (string, error) { return r.home, nil }}.Secrets()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "settings.env"), []byte("FOMO_IDENTITY=agent-eva\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, errs, code := r.fm([]string{"setup"}); code != 0 {
		t.Fatalf("setup: exit %d %s", code, errs)
	}
	_, errs, code := r.fm([]string{"claude"})
	var warnings []string
	for _, line := range strings.Split(errs, "\n") {
		if strings.HasPrefix(line, "warning:") && strings.Contains(line, "FOMO_IDENTITY") {
			warnings = append(warnings, line)
		}
	}
	if code != 0 || r.start.starts != 1 || len(warnings) != 1 || !strings.Contains(warnings[0], filepath.Join(r.place, ".env")) || strings.Contains(errs, "hunter2") {
		t.Errorf("exit %d, starts %d, warnings %q, stderr %q", code, r.start.starts, warnings, errs)
	}
	r.write(t, ".env", "FOMO_IDENTITY=agent-one\n")
	if _, errs, _ := r.fm([]string{"claude"}); strings.Contains(errs, "FOMO_IDENTITY") {
		t.Errorf("a place with an identity warned: %q", errs)
	}
}

// `run` is unchanged: a folder that is not a git top level is refused, so a tab with no product folder is no session.
func TestRunStillRefusesAFolderThatIsNotARepository(t *testing.T) {
	r := newFmRig(t)
	r.e.cwd = t.TempDir()
	var out, errs bytes.Buffer
	code := run([]string{"run", "claude", "--repo", r.repo}, &out, &errs, r.e)
	if code != exitFailed || !strings.Contains(errs.String(), "is not in a git repository") || r.start.starts != 0 {
		t.Errorf("exit %d, stderr %q, starts %d", code, errs.String(), r.start.starts)
	}
}

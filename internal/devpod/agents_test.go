package devpod_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
)

const (
	factoryFile = "/home/agent/project/factory.toml"
	suiteTag    = "v0.20261212.9"
)

// agentsPod answers the pod's side of the package step: factory.toml's text, the machine type and the tool's install.
func agentsPod(toml string, installRC int, installOut string) func(call) (int, string, error) {
	return func(c call) (int, string, error) {
		switch {
		case isInstall(c):
			return installRC, installOut, nil
		case strings.Contains(c.command, "cat ") && strings.Contains(c.command, factoryFile):
			return 0, toml, nil
		case c.command == "uname -m":
			return 0, "x86_64\n", nil
		}
		return 0, "", nil
	}
}

// releases is a stand-in for the suite's release downloads on 127.0.0.1: a manifest and a binary. It counts requests. The
// manifest lists the named tool with manifestSHA, and model-use (which `up` places on every pod) with the binary's own sum
// unless it is the named tool; every file is the binary. requests counts the downloads of the named tool's own file alone:
// model-use's and the manifest's do not count, as `up` fetches those on every pod.
func releases(t *testing.T, binary []byte, manifestSHA string, tool string) (url string, requests *atomic.Int32) {
	requests = new(atomic.Int32)
	type file struct {
		Name   string `json:"name"`
		SHA256 string `json:"sha256"`
	}
	type entry struct {
		Version string          `json:"version"`
		Files   map[string]file `json:"files"`
	}
	tools := map[string]entry{}
	mux := http.NewServeMux()
	add := func(name, sha string) {
		tools[name] = entry{"1.0.0", map[string]file{"linux-amd64": {name + "-linux-amd64", sha}}}
		mux.HandleFunc("/download/"+suiteTag+"/"+name+"-linux-amd64", func(w http.ResponseWriter, _ *http.Request) {
			if name == tool {
				requests.Add(1)
			}
			w.Write(binary)
		})
	}
	add(tool, manifestSHA)
	if tool != "model-use" {
		add("model-use", sum(binary))
	}
	manifest, _ := json.Marshal(map[string]any{"suite": suiteTag, "tools": tools})
	mux.HandleFunc("/download/"+suiteTag+"/manifest.json", func(w http.ResponseWriter, _ *http.Request) { w.Write(manifest) })
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s.URL, requests
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// isInstall is the work user's run of the tool: `fomo-agents install --project --config <factory.toml> <repo>`, quoted twice by the shell wrapper.
func isInstall(c call) bool {
	return strings.Contains(c.command, "/usr/local/bin/fomo-agents") && strings.Contains(c.command, "install --project") && strings.Contains(c.command, factoryFile)
}

func installs(r *rig) []call { return r.pod.with(isInstall) }

func bringWith(r *rig, harness string, latest bool, d devpod.Deps) (devpod.Up, error) {
	return devpod.Bring(context.Background(), d, r.cfg, devpod.UpRequest{Plan: "p1", Harness: harness, Latest: latest, PublicKey: callerKey})
}

// Claims 1 and 4: with [agents] the tool runs after the set-up and the update, as the work user, in the project's
// checkout; its tag and its warnings reach the result, a warning never fails `up`, and a harness the file does not list
// gets a warning of the tool's own.
func TestAgentsToolRunsAfterSetupAndUpdateAndItsWarningsReachTheResult(t *testing.T) {
	binary := []byte("fake-binary")
	url, _ := releases(t, binary, sum(binary), "fomo-agents")
	r := newRig()
	r.cfg.Commands.Update["opencode"] = "update-oc"
	r.pod.on = agentsPod("linear_team = \"X\"\n[agents]\nharnesses = [\"claude\"]\n", 0, "package: v1.2.0\nwarning: claude agent step-executor: model \"nope\" is not taken\nnote: x\nplaced 9 skills\n")
	d := r.deps()
	d.Suite, d.ReleasesURL = suiteTag, url
	up, err := bringWith(r, "opencode", true, d)
	if err != nil {
		t.Fatal(err)
	}
	order := map[string]int{}
	for i, c := range r.pod.calls {
		for k, m := range map[string]string{"setup": "setup-cmd", "update": "update-oc", "install": "install --project", "guard": "setsid nohup"} {
			if _, seen := order[k]; !seen && strings.Contains(c.command, m) {
				order[k] = i
			}
		}
	}
	if !(order["setup"] < order["update"] && order["update"] < order["install"] && order["install"] < order["guard"]) {
		t.Errorf("the order of commands is %v", order)
	}
	if got := installs(r); len(got) != 1 || !strings.Contains(got[0].command, "setpriv --reuid=agent") {
		t.Errorf("the tool did not run once as the work user: %+v", got)
	}
	var uploaded []byte
	for _, c := range r.pod.with(func(c call) bool { return c.command == "upload /usr/local/bin/fomo-agents" }) {
		uploaded = c.stdin
	}
	if string(uploaded) != "fake-binary" || !has(r.pod.calls, devpod.AsPool, "chmod 755 '/usr/local/bin/fomo-agents'") {
		t.Error("the downloaded tool was not put on the pod and made runnable")
	}
	joined := strings.Join(up.Warnings, "\n")
	if up.Package != "v1.2.0" || !strings.Contains(joined, `claude agent step-executor: model "nope"`) || !strings.Contains(joined, "note: x") ||
		!strings.Contains(joined, "opencode is not one of the harnesses in agents.harnesses") || !strings.Contains(joined, "claude") || len(r.pool.releases) != 0 {
		t.Errorf("up is %+v, releases %v", up, r.pool.releases)
	}
}

// Claim 3 (must catch): only a real [agents] table places the package. A comment, a string, a table with a similar name and
// a missing file place nothing and warn of nothing, but the work user is still marked a Factory host (decision 2: on every
// dev pod), so the tool is put on the pod and `host set` runs.
func TestAgentsToolIsOnlyForARealAgentsTable(t *testing.T) {
	for name, c := range map[string]struct {
		toml string
		runs bool
	}{
		"no file":             {"", false},
		"a comment":           {"# the [agents] table comes later\nx = 1\n", false},
		"a string":            {"note = \"[agents]\"\n", false},
		"a multi-line string": {"note = '''\n[agents]\nmodel = \"x\"\n'''\n", false},
		"a similar table":     {"[agentsx]\nmodel = \"x\"\n", false},
		"the table":           {"[agents]\n", true},
		"only a sub-table":    {"[agents.claude]\nmodel = \"opus\"\n", true},
	} {
		t.Run(name, func(t *testing.T) {
			binary := []byte("b")
			url, requests := releases(t, binary, sum(binary), "fomo-agents")
			r := newRig()
			r.pod.on = agentsPod(c.toml, 0, "package: v1.0.0\n")
			d := r.deps()
			d.Suite, d.ReleasesURL = suiteTag, url
			up, err := bringWith(r, "claude", false, d)
			if err != nil {
				t.Fatal(err)
			}
			marked := len(r.pod.with(func(c call) bool {
				return strings.Contains(c.command, "/usr/local/bin/fomo-agents") && strings.Contains(c.command, "host set --keep")
			})) == 1
			if ran := len(installs(r)) == 1; ran != c.runs || !marked || requests.Load() != 1 || (!c.runs && (up.Package != "" || len(up.Warnings) != 0)) {
				t.Errorf("the install ran %v (want %v), host marked %v, %d downloads, up %+v", ran, c.runs, marked, requests.Load(), up)
			}
		})
	}
}

// Claim 2: a non-zero exit of the tool fails `up` at the set-up stage and removes the pod, with its output scrubbed.
func TestAgentsToolFailureFailsUpAtTheSetUpStageScrubbed(t *testing.T) {
	binary := []byte("b")
	url, _ := releases(t, binary, sum(binary), "fomo-agents")
	r := newRig()
	r.pod.on = agentsPod("[agents]\n", 3, "fomo-agents: unknown tag v9 with "+guardedText+"\n")
	d := r.deps()
	d.Suite, d.ReleasesURL = suiteTag, url
	_, err := devpod.Bring(context.Background(), d, r.cfg, devpod.UpRequest{Plan: "p1", Harness: "claude", PublicKey: callerKey, Secrets: []devpod.Secret{{File: guardedFile, Value: guardedText}}})
	var stage devpod.StageError
	if err == nil || !errorsAs(err, &stage) || stage.Stage != "set-up" || !strings.Contains(err.Error(), "unknown tag v9") || strings.Contains(err.Error(), guardedText) || len(r.pool.releases) != 1 {
		t.Errorf("error %v, releases %v", err, r.pool.releases)
	}
}

// Claim 5 (download): the binary is checked against the release's manifest; a sha256 mismatch is refused, and so is a
// manifest without the tool, and `up` goes on without the package and says so.
func TestAgentsToolDownloadIsRefusedOnAMismatchOrAMissingTool(t *testing.T) {
	binary := []byte("real")
	for name, c := range map[string]struct{ sha, tool, want string }{
		"sha256 mismatch":  {sum([]byte("other")), "fomo-agents", "its sha256 is " + sum(binary)},
		"no tool in suite": {sum(binary), "other-tool", "has no fomo-agents"},
	} {
		t.Run(name, func(t *testing.T) {
			url, _ := releases(t, binary, c.sha, c.tool)
			r := newRig()
			r.pod.on = agentsPod("[agents]\n", 0, "")
			d := r.deps()
			d.Suite, d.ReleasesURL = suiteTag, url
			up, err := bringWith(r, "claude", false, d)
			if err != nil || len(installs(r)) != 0 || len(r.pod.with(func(c call) bool { return c.command == "upload /usr/local/bin/fomo-agents" })) != 0 ||
				len(up.Warnings) != 1 || !strings.Contains(up.Warnings[0], "not placed") || !strings.Contains(up.Warnings[0], c.want) {
				t.Errorf("up %+v, err %v", up, err)
			}
		})
	}
}

// Claim 5 (devel): a local build has no release to download from: refused with a clear message, nothing is requested,
// and `up` goes on.
func TestAgentsToolIsRefusedForALocalBuild(t *testing.T) {
	binary := []byte("b")
	url, requests := releases(t, binary, sum(binary), "fomo-agents")
	r := newRig()
	r.pod.on = agentsPod("[agents]\n", 0, "")
	d := r.deps()
	d.Suite, d.ReleasesURL = "(devel)", url
	up, err := bringWith(r, "claude", false, d)
	if err != nil || requests.Load() != 0 || len(installs(r)) != 0 || len(up.Warnings) != 2 || !strings.Contains(up.Warnings[0], "local build (devel)") || !strings.Contains(up.Warnings[1], "model-use was not placed") {
		t.Errorf("up %+v, err %v, %d downloads", up, err, requests.Load())
	}
}

const (
	repoA = "/home/agent/a"
	repoB = "/home/agent/b"
)

// twoRepos answers a pod with two clones: the text of each one's factory.toml, and the exit and output of the install run in each.
func twoRepos(files map[string]string, rc map[string]int, out map[string]string) func(call) (int, string, error) {
	return func(c call) (int, string, error) {
		for repo, text := range files {
			switch {
			case strings.Contains(c.command, "install --project") && strings.Contains(c.command, repo+"/factory.toml"):
				return rc[repo], out[repo], nil
			case strings.Contains(c.command, "cat ") && strings.Contains(c.command, repo+"/factory.toml"):
				return 0, text, nil
			}
		}
		if c.command == "uname -m" {
			return 0, "x86_64\n", nil
		}
		return 0, "", nil
	}
}

// Decisions 9 and 13 (must catch: two placings, or a placing as root in the clone): of two repositories, the one with
// [agents] gets the project-mode install alone, as the work user, in its own clone, and no home-folder install; the one
// without is untouched. `up` writes no environment variable and no settings, a warning of the install reaches the result,
// and the install is not asked to write anything in the work user's settings (no --user-settings).
func TestAgentsProjectModeIsForTheRepositoryWithAgentsAlone(t *testing.T) {
	binary := []byte("b")
	url, _ := releases(t, binary, sum(binary), "fomo-agents")
	r := newRig()
	r.cfg.Repos = []string{repoB, repoA}
	r.pod.on = twoRepos(map[string]string{repoA: "[agents]\n[agents.claude]\nmodel = \"opus\"\n", repoB: "linear_team = \"X\"\n"},
		nil, map[string]string{repoA: "package: v1.4.0\nwarning: kept the placed .fomo\n"})
	d := r.deps()
	d.Suite, d.ReleasesURL = suiteTag, url
	up, err := bringWith(r, "claude", false, d)
	if err != nil {
		t.Fatal(err)
	}
	runs := r.pod.with(func(c call) bool {
		return strings.Contains(c.command, "/usr/local/bin/fomo-agents") && strings.Contains(c.command, "install")
	})
	if len(runs) != 1 || runs[0].role != devpod.AsPool || !strings.Contains(runs[0].command, "setpriv --reuid=agent") ||
		!strings.Contains(runs[0].command, "install --project --config ") || strings.Contains(runs[0].command, "--user-settings") || !strings.Contains(runs[0].command, repoA+"/factory.toml") ||
		strings.Contains(runs[0].command, repoB) || strings.Contains(runs[0].command, "install --config") {
		t.Fatalf("the install runs are %+v", runs)
	}
	if len(r.pod.with(func(c call) bool { return strings.Contains(c.command, "/etc/environment") })) != 0 {
		t.Error("up wrote /etc/environment; it writes no environment variable and no settings")
	}
	if up.Package != "v1.4.0" || len(up.Warnings) != 1 || up.Warnings[0] != "warning: kept the placed .fomo" {
		t.Errorf("up is %+v", up)
	}
}

// A project-mode exit 3 in any repository fails `up` at the set-up stage and removes the pod; the repositories after it are not placed.
func TestAgentsProjectModeExit3FailsTheStage(t *testing.T) {
	binary := []byte("b")
	url, _ := releases(t, binary, sum(binary), "fomo-agents")
	r := newRig()
	r.cfg.Repos = []string{repoA, repoB}
	r.pod.on = twoRepos(map[string]string{repoA: "[agents]\n", repoB: "[agents]\n"}, map[string]int{repoA: 3}, map[string]string{repoA: "fomo-agents: no release meets ^9\n"})
	d := r.deps()
	d.Suite, d.ReleasesURL = suiteTag, url
	_, err := bringWith(r, "claude", false, d)
	var stage devpod.StageError
	if err == nil || !errors.As(err, &stage) || stage.Stage != "set-up" || !strings.Contains(err.Error(), "no release meets") || len(r.pool.releases) != 1 ||
		len(r.pod.with(func(c call) bool { return strings.Contains(c.command, "install --project") })) != 1 {
		t.Errorf("error %v, releases %v", err, r.pool.releases)
	}
}

// model-use is placed on every pod, with or without [agents] or [report], as a download whose sha256 the manifest vouches
// for; a bad sha256 or a local build places nothing and `up` warns and goes on.
func TestUpPlacesModelUseAfterAGoodSHA256AndNotAfterABadOne(t *testing.T) {
	binary := []byte("usage-reader")
	placed := func(r *rig) []call {
		return r.pod.with(func(c call) bool { return c.command == "upload /usr/local/bin/model-use" })
	}
	for name, c := range map[string]struct {
		sha    string
		placed bool
	}{"a good sha256": {sum(binary), true}, "a bad sha256": {sum([]byte("other")), false}} {
		t.Run(name, func(t *testing.T) {
			url, _ := releases(t, binary, c.sha, "model-use")
			r := newRig()
			r.pod.on = agentsPod("", 0, "")
			d := r.deps()
			d.Suite, d.ReleasesURL = suiteTag, url
			up, err := bringWith(r, "claude", false, d)
			if err != nil {
				t.Fatal(err)
			}
			got := placed(r)
			if c.placed {
				if len(got) != 1 || string(got[0].stdin) != string(binary) || !has(r.pod.calls, devpod.AsPool, "chmod 755 '/usr/local/bin/model-use'") || len(up.Warnings) != 0 {
					t.Errorf("model-use was not placed and made runnable: %+v, up %+v", got, up)
				}
			} else if len(got) != 0 || len(up.Warnings) != 1 || !strings.Contains(up.Warnings[0], "model-use was not placed") || !strings.Contains(up.Warnings[0], "its sha256 is") {
				t.Errorf("model-use was placed, or `up` did not warn: %+v, up %+v", got, up)
			}
		})
	}
}

// model-use is never a reason for `up` to fail: a failed machine-type read, upload or chmod is a warning and the pod comes up
// without it (decision 10), while fomo-agents's own failures still fail the stage.
func TestUpWarnsAndGoesOnWhenModelUseCannotBePlaced(t *testing.T) {
	binary := []byte("usage-reader")
	for name, fails := range map[string]func(c call) (int, string, error){
		"the machine type": func(c call) (int, string, error) { return 1, "no", nil },
		"the upload":       func(c call) (int, string, error) { return 0, "", errors.New("link down") },
		"the chmod":        func(c call) (int, string, error) { return 1, "read-only", nil },
	} {
		t.Run(name, func(t *testing.T) {
			url, _ := releases(t, binary, sum(binary), "model-use")
			r := newRig()
			base := agentsPod("", 0, "")
			r.pod.on = func(c call) (int, string, error) {
				switch {
				case name == "the machine type" && c.command == "uname -m",
					name == "the upload" && c.command == "upload /usr/local/bin/model-use",
					name == "the chmod" && strings.HasPrefix(c.command, "chmod 755 '/usr/local/bin/model-use'"):
					return fails(c)
				}
				return base(c)
			}
			d := r.deps()
			d.Suite, d.ReleasesURL = suiteTag, url
			up, err := bringWith(r, "claude", false, d)
			if err != nil || len(r.pool.releases) != 0 || len(up.Warnings) != 1 || !strings.Contains(up.Warnings[0], "model-use was not placed") {
				t.Errorf("up %+v, err %v, releases %v", up, err, r.pool.releases)
			}
		})
	}
}

func errorsAs(err error, target *devpod.StageError) bool { return errors.As(err, target) }

// A tool in the --pod-tools folder goes on the pod from the folder (those bytes, one note naming its sha256, the release is
// not asked for it); a tool the folder lacks still comes from the release.
func TestPodToolsFolderReplacesTheReleaseForTheToolsItHolds(t *testing.T) {
	released := []byte("released-binary")
	url, requests := releases(t, released, sum(released), "fomo-agents")
	dir := t.TempDir()
	local := []byte("local-model-use")
	if err := os.WriteFile(filepath.Join(dir, "model-use"), local, 0o600); err != nil {
		t.Fatal(err)
	}
	r := newRig()
	r.pod.on = agentsPod("[agents]\n", 0, "")
	d := r.deps()
	d.Suite, d.ReleasesURL, d.ToolsDir = suiteTag, url, dir
	up, err := bringWith(r, "claude", false, d)
	if err != nil {
		t.Fatal(err)
	}
	put := func(tool string) []byte {
		var data []byte
		for _, c := range r.pod.with(func(c call) bool { return c.command == "upload /usr/local/bin/"+tool }) {
			data = c.stdin
		}
		return data
	}
	note := "note: model-use placed from " + dir + " (sha256 " + sum(local) + ")"
	if string(put("model-use")) != string(local) || string(put("fomo-agents")) != string(released) || requests.Load() != 1 ||
		!has(r.pod.calls, devpod.AsPool, "chmod 755 '/usr/local/bin/model-use'") || !strings.Contains(strings.Join(up.Warnings, "\n"), note) {
		t.Errorf("model-use %q, fomo-agents %q, %d release downloads of fomo-agents, warnings %v", put("model-use"), put("fomo-agents"), requests.Load(), up.Warnings)
	}
}

// A --pod-tools folder that is missing, or holds none of the pod's tools, is refused with the folder named.
func TestCheckToolsDirRefusesAMissingOrEmptyFolder(t *testing.T) {
	empty := t.TempDir()
	for _, dir := range []string{filepath.Join(empty, "absent"), empty} {
		if err := devpod.CheckToolsDir(dir, devpod.PodTools...); err == nil || !strings.Contains(err.Error(), dir) {
			t.Errorf("%s: %v", dir, err)
		}
	}
	if err := os.WriteFile(filepath.Join(empty, "pod-login"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := devpod.CheckToolsDir(empty, devpod.PodTools...); err != nil {
		t.Error(err)
	}
}

// A harness that was removed is refused before a pod is rented, naming the ones that remain.
func TestHarnessPIIsRefusedBeforeAnythingIsRented(t *testing.T) {
	r := newRig()
	_, err := bringWith(r, "pi", false, r.deps())
	if err == nil || !strings.Contains(err.Error(), "claude, opencode") || len(r.pool.requests) != 0 {
		t.Errorf("err %v, %d requests", err, len(r.pool.requests))
	}
}

// "pi" in a project's agents.harnesses is a retired name: it does not make the list one that decides the package defaults.
func TestAPiOnlyHarnessListDoesNotReportPackageDefaults(t *testing.T) {
	binary := []byte("fake-binary")
	url, _ := releases(t, binary, sum(binary), "fomo-agents")
	r := newRig()
	r.pod.on = agentsPod("[agents]\nharnesses = [\"pi\"]\n", 0, "package: v1.2.0\n")
	d := r.deps()
	d.Suite, d.ReleasesURL = suiteTag, url
	up, err := bringWith(r, "claude", false, d)
	if err != nil {
		t.Fatal(err)
	}
	if joined := strings.Join(up.Warnings, "\n"); strings.Contains(joined, "not one of the harnesses") {
		t.Errorf("a list holding only pi decided the defaults: %s", joined)
	}
}

// The work user (not root: the package is placed as that user) is made a Factory host before the package is placed for it.
func TestTheWorkUserIsMadeAFactoryHostBeforeThePackageIsPlaced(t *testing.T) {
	binary := []byte("fake-binary")
	url, _ := releases(t, binary, sum(binary), "fomo-agents")
	r := newRig()
	r.pod.on = agentsPod("[agents]\n", 0, "package: v1.2.0\n")
	d := r.deps()
	d.Suite, d.ReleasesURL = suiteTag, url
	if _, err := bringWith(r, "claude", false, d); err != nil {
		t.Fatal(err)
	}
	isHost := func(c call) bool {
		return strings.Contains(c.command, "/usr/local/bin/fomo-agents") && strings.Contains(c.command, "host set --keep")
	}
	host := r.pod.with(isHost)
	if len(host) != 1 || !strings.Contains(host[0].command, "setpriv --reuid=agent") {
		t.Fatalf("the host file was not written once as the work user: %+v", host)
	}
	hostAt, installAt := -1, -1
	for i, c := range r.pod.calls {
		switch {
		case isHost(c):
			hostAt = i
		case isInstall(c):
			installAt = i
		}
	}
	if hostAt < 0 || hostAt > installAt {
		t.Errorf("the host file was written at call %d and the package placed at %d", hostAt, installAt)
	}
}

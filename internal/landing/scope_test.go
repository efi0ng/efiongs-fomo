package landing

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Claim 2: the scope code is given only the kept environment names and a time limit; its time-out is a full scope.
func TestTheScopeCodeSeesOnlyTheKeptEnvironmentAndIsCutAtItsTimeLimit(t *testing.T) {
	r := newRig(t, nil)
	base := r.mainHead()
	script := `printf '{"key":"full","tests":[],"uncovered":"env: %s","static":true}' "$(env | cut -d= -f1 | sort | tr '\n' ' ')"` + "\n"
	head := r.branch("feat", base, map[string]string{"scope.sh": script})
	r.env.Environ = append(r.env.Environ, "PATH="+os.Getenv("PATH"), "MAX_SPEND_USD=1", "GIT_SSH_COMMAND=ssh -i key")

	p := mustPrepare(t, r, r.request("feat", head, base))
	if p.Scope.Key != Full {
		t.Fatalf("scope %#v", p.Scope)
	}
	allowed := map[string]bool{"PWD": true, "SHLVL": true, "_": true, "OLDPWD": true}
	for _, name := range keptEnvironment {
		allowed[name] = true
	}
	for _, name := range strings.Fields(strings.TrimPrefix(p.Scope.Uncovered, "env:")) {
		if !allowed[name] {
			t.Errorf("the scope code was given %s", name)
		}
	}

	r.env.Settings.Limits.Scope = 1
	slow := r.branch("slow", base, map[string]string{"scope.sh": "exec sleep 5\n"})
	p = mustPrepare(t, r, r.request("slow", slow, base))
	if p.Scope.Key != Full || !strings.HasPrefix(p.Scope.Uncovered, FailedWords+": no answer in 1s") {
		t.Fatalf("a scope that does not answer: %#v", p.Scope)
	}
}

// Claim 2: the branch's code never runs as root, and runs as the separate user wherever the host has one.
func TestTheScopeCodeRunsAsTheSeparateUserAndNeverAsRoot(t *testing.T) {
	r := newRig(t, nil)
	base := r.mainHead()
	head := r.branch("feat", base, map[string]string{"app/x.txt": "c\n"})
	var argvs [][]string
	r.env.Run = func(_ context.Context, c Command) Result {
		argvs = append(argvs, c.Argv)
		return Result{Stdout: passScope}
	}
	cases := []struct {
		name     string
		euid     int
		user     int // -1: the host has none
		wantArgv string
		wantFull bool
	}{
		{"root with no such user", 0, -1, "", true},
		{"root with the user", 0, 1500, "sudo -n -H -u scoper sh scope.sh", false},
		{"the job's own user with the user present", 1000, 1500, "sudo -n -H -u scoper sh scope.sh", false},
		{"a scope user that is root", 0, 0, "", true},
		{"the job's own user, and a scope user that is root", 1000, 0, "", true},
		{"already that user", 1500, 1500, "sh scope.sh", false},
		{"no such user, not root", 1000, -1, "sh scope.sh", false},
	}
	for _, c := range cases {
		argvs = nil
		r.env.Host = Host{EUID: func() int { return c.euid }, Lookup: func(string) (int, bool) { return c.user, c.user >= 0 }}
		p := mustPrepare(t, r, r.request("feat", head, base))
		got := ""
		if len(argvs) > 0 {
			got = strings.Join(argvs[0][:len(argvs[0])-2], " ")
		}
		if got != c.wantArgv || (p.Scope.Key == Full && p.Scope.Uncovered != "") != c.wantFull {
			t.Errorf("%s: ran %q, scope %#v", c.name, got, p.Scope)
		}
	}
}

// Claim 3: a scope that fails, contradicts itself or is uncovered is full, with its reason.
func TestAScopeThatFailsContradictsItselfOrIsUncoveredIsFullWithItsReason(t *testing.T) {
	r := newRig(t, nil)
	base := r.mainHead()
	cases := []struct{ name, script, reason string }{
		{"exits badly", "echo boom >&2; exit 3\n", "exit status 3: boom"},
		{"prints no JSON", "echo hello\n", "its output could not be read"},
		{"misses a field", `echo '{"key":"full"}'` + "\n", "its output could not be read"},
		{"a test with a blank", `echo '{"key":"g","tests":["a b"],"uncovered":"","static":true}'` + "\n", "its output could not be read"},
		{"none with tests", `echo '{"key":"none","tests":["t/a"],"uncovered":"","static":false}'` + "\n", "its output contradicts itself: none with tests"},
		{"none with static checks", `echo '{"key":"none","tests":[],"uncovered":"","static":true}'` + "\n", "its output contradicts itself: none with static checks"},
		{"full with tests", `echo '{"key":"full","tests":["t/a"],"uncovered":"","static":true}'` + "\n", "its output contradicts itself: full with tests"},
	}
	for i, c := range cases {
		head := r.branch("b", base, map[string]string{"scope.sh": c.script, "app/n.txt": string(rune('a' + i))})
		p := mustPrepare(t, r, r.request("b", head, base))
		if p.Scope.Key != Full || p.Scope.Uncovered != FailedWords+": "+c.reason {
			t.Errorf("%s: %#v", c.name, p.Scope)
		}
	}
	head := r.branch("b", base, map[string]string{"scope.json": scopeJSON("tools", "docs/new.txt", "t/a")})
	if p := mustPrepare(t, r, r.request("b", head, base)); p.Scope.Key != Full || len(p.Scope.Tests) != 0 || p.Scope.Uncovered != "docs/new.txt" {
		t.Errorf("an uncovered path: %#v", p.Scope)
	}
}

// Claim 4: the host's rules hold whatever the merged table says.
func TestTheHostsRulesHoldWhateverTheMergedTableSays(t *testing.T) {
	r := newRig(t, nil)
	base := r.mainHead()
	none := map[string]string{"scope.json": scopeJSON(None, "")}
	with := func(files map[string]string) map[string]string {
		out := map[string]string{"scope.json": none["scope.json"]}
		for k, v := range files {
			out[k] = v
		}
		return out
	}
	cases := []struct {
		name, branch string
		files        map[string]string
		key          string
		tests        string
		note         string
		scopeRuns    bool
	}{
		{"a diff of the scope's own rules is never none", "b1", with(map[string]string{"rules/r.txt": "e\n"}), TestsOnly, "t/rules_test", "", true},
		{"a diff of cards only needs no pod and no scope code", "b2", map[string]string{"docs/map/a.md": "edited\n"}, None, "", CardsOnly, false},
		{"an added card is no card edit", "b3", map[string]string{"docs/map/new.md": "n\n"}, Full, "", "", true},
		{"the index is no card", "b4", map[string]string{"docs/map/README.md": "edited\n"}, Full, "", "", true},
		{"a card and a code file", "b5", map[string]string{"docs/map/a.md": "e2\n", "app/x.txt": "e\n"}, Full, "", "", true},
		{"an empty diff on an audit branch", "wip/audit-1", nil, None, "", CardsOnly, false},
		{"an empty diff on any other branch", "b6", nil, Full, "", "", true},
	}
	for _, c := range cases {
		head := r.branch(c.branch, base, c.files)
		r.scopes = 0
		p := mustPrepare(t, r, r.request(c.branch, head, base))
		if p.Scope.Key != c.key || strings.Join(p.Scope.Tests, " ") != c.tests || p.Scope.Note != c.note || (r.scopes > 0) != c.scopeRuns {
			t.Errorf("%s: scope %#v, scope code ran %d times", c.name, p.Scope, r.scopes)
		}
	}
}

func TestLoadRefusesAnUnknownAndAMissingKeyByNameAndIgnoresOtherToolsTables(t *testing.T) {
	keys := t.TempDir() // an absolute path on every platform
	good := settingsText(filepath.Join(keys, "k"), filepath.Join(keys, "p"))
	cases := []struct{ name, text, want string }{
		{"an unknown key", strings.Replace(good, "[landing.limits]", "surprise = 1\n\n[landing.limits]", 1), "unknown key landing.surprise"},
		{"the old release_tags", strings.Replace(good, "[landing.limits]", "release_tags = \"v*\"\n\n[landing.limits]", 1), "unknown key landing.release_tags"},
		{"an unknown limit", good + "oops = 1\n", "unknown key landing.limits.oops"},
		{"a missing key", strings.Replace(good, "start_script = \"ci/start.sh\"\n", "", 1), "start_script is missing"},
		{"a missing limit", strings.Replace(good, "grace_seconds = 20\n", "", 1), "limits.grace_seconds is missing"},
		{"a cap above its ceiling", strings.Replace(good, "spend_default = 0.67", "spend_default = 5", 1), "spend_default must be"},
		{"negative suite workers", strings.Replace(good, "[landing.limits]", "suite_workers = -1\n\n[landing.limits]", 1), "suite_workers must not be negative"},
		{"no table", "[other]\na = 1\n", "has no [landing] table"},
	}
	for _, c := range cases {
		folder := t.TempDir()
		os.WriteFile(filepath.Join(folder, "factory.toml"), []byte(c.text), 0o600)
		if _, err := Load(folder); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	folder := t.TempDir()
	os.WriteFile(filepath.Join(folder, "factory.toml"), []byte(good), 0o600)
	if s, err := Load(folder); err != nil || s.StartScript != "ci/start.sh" || s.Limits.Scope != 20 || s.SuiteWorkers != 0 {
		t.Errorf("a good table with another tool's: %v %#v", err, s)
	}
	os.WriteFile(filepath.Join(folder, "factory.toml"), []byte(strings.Replace(good, "[landing.limits]", "suite_workers = 12\n\n[landing.limits]", 1)), 0o600)
	if s, err := Load(folder); err != nil || s.SuiteWorkers != 12 {
		t.Errorf("suite_workers = 12: %v %d", err, s.SuiteWorkers)
	}
}

func TestLoadTakesALinuxDeployKeyOnEveryPlatformAndRefusesARelativeOne(t *testing.T) {
	cases := []struct {
		name, key, proof, want string
	}{
		{"Linux paths", "/srv/ci/.ssh/deploy", "/etc/landing/deploy.sha256", ""},
		{"a relative key", "ci/deploy", "/etc/landing/deploy.sha256", "deploy_key must be an absolute path"},
		{"a relative proof", "/srv/ci/.ssh/deploy", "deploy.sha256", "deploy_key_proof must be an absolute path"},
		{"a dot-relative key", "./deploy", "/etc/landing/deploy.sha256", "deploy_key must be an absolute path"},
	}
	for _, c := range cases {
		folder := t.TempDir()
		os.WriteFile(filepath.Join(folder, "factory.toml"), []byte(settingsText(c.key, c.proof)), 0o600)
		s, err := Load(folder)
		switch {
		case c.want == "" && (err != nil || s.DeployKey != c.key || s.DeployKeyProof != c.proof):
			t.Errorf("%s: %v %q %q", c.name, err, s.DeployKey, s.DeployKeyProof)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
}

// Claim: the scope's "pod" is the product's word for the pod to rent, kept when an uncovered path or the host's floor
// changes the scope; a failed scope names none.
func TestTheScopesPodIsKeptWhateverBecomesOfTheScopeButAFailure(t *testing.T) {
	r := newRig(t, nil)
	base := r.mainHead()
	cases := []struct {
		name, script, key, pod string
	}{
		{"named", `echo '{"key":"g","tests":["t/a"],"uncovered":"","static":true,"pod":"cpu"}'`, "g", PodCPU},
		{"no field", `echo '{"key":"full","tests":[],"uncovered":"","static":true}'`, Full, ""},
		{"null", `echo '{"key":"full","tests":[],"uncovered":"","static":true,"pod":null}'`, Full, ""},
		{"no text", `echo '{"key":"full","tests":[],"uncovered":"","static":true,"pod":5}'`, Full, "5"},
		{"uncovered", `echo '{"key":"g","tests":["t/a"],"uncovered":"app/x","static":true,"pod":"cpu"}'`, Full, PodCPU},
		{"failed", `echo '{"pod":"cpu"}'; exit 3`, Full, ""},
	}
	for i, c := range cases {
		head := r.branch("b", base, map[string]string{"scope.sh": c.script + "\n", "app/n.txt": string(rune('a' + i))})
		if p := mustPrepare(t, r, r.request("b", head, base)); p.Scope.Key != c.key || p.Scope.Pod != c.pod {
			t.Errorf("%s: %#v", c.name, p.Scope)
		}
	}
	head := r.branch("b", base, map[string]string{"scope.json": `{"key":"none","tests":[],"uncovered":"","static":false,"pod":"cpu"}`, "rules/r.txt": "e\n"})
	if p := mustPrepare(t, r, r.request("b", head, base)); p.Scope.Key != TestsOnly || p.Scope.Pod != PodCPU {
		t.Errorf("the host's floor: %#v", p.Scope)
	}
}

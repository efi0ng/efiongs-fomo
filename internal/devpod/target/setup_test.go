package target_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/pins"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/target"
	"github.com/efi0ng/efiongs-fomo/internal/podssh/sshtest"
)

// fakeAgents is the fomo-agents of these tests (a copy of the test binary named so, placed by the install): it logs each call to
// <folder>/agents-state/log and answers the three commands the set-up runs, each a change the first time only.
func fakeAgents(args []string) int {
	self, _ := os.Executable()
	state := filepath.Join(filepath.Dir(self), "..", "..", "agents-state")
	os.MkdirAll(state, 0o755)
	if f, err := os.OpenFile(filepath.Join(state, "log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		fmt.Fprintln(f, strings.Join(args, " "))
		f.Close()
	}
	switch args[0] {
	case "install":
		dir := args[len(args)-1]
		if text, _ := os.ReadFile(filepath.Join(dir, "factory.toml")); strings.Contains(string(text), "[hooks]") {
			placeFakeLauncher(self, dir)
		}
		marker := filepath.Join(state, "placed-"+filepath.Base(dir))
		if _, err := os.Stat(marker); err != nil {
			os.WriteFile(marker, nil, 0o644)
			fmt.Printf("placed 3 skills and 2 agents in %s\n", dir)
		} else {
			fmt.Printf("unchanged: 3 skills and 2 agents in %s\n", dir)
		}
	case "host": // `host set --keep`: the account's own file, made once and then kept
		marker := filepath.Join(state, "host-set")
		if _, err := os.Stat(marker); err != nil {
			os.WriteFile(marker, nil, 0o644)
			fmt.Println("host: " + marker + ": takes the Factory's range")
		} else {
			fmt.Println("host: kept " + marker + ": takes the Factory's range")
		}
	case "settings":
		var clones []string
		for i, a := range args {
			if a == "--clone" {
				clones = append(clones, args[i+1])
			}
		}
		file, want := filepath.Join(state, "settings.txt"), strings.Join(clones, "\n")
		if have, _ := os.ReadFile(file); string(have) != want {
			os.WriteFile(file, []byte(want), 0o644)
			fmt.Printf("changed %s\nsettings: 1 of 3 files changed\n", file)
		} else {
			fmt.Println("settings: nothing changed (0 of 3 files)")
		}
	case "hook":
		for i, a := range args {
			if a == "--config" {
				text, _ := os.ReadFile(filepath.Join(filepath.Dir(args[i+1]), "hook-"+runtime.GOOS+".txt"))
				fmt.Println(strings.TrimSpace(string(text)))
			}
		}
	}
	return 0
}

// setupEnv is an account with the fake release, a server's worth of repositories (bare, read from files) and the events of a run in
// the order they came: the lines said, a login asked, and a hook's output.
type setupEnv struct {
	t       *testing.T
	a       *account
	tools   []pins.Tool
	base    string
	mu      sync.Mutex
	events  []string
	loginIn map[string]error
	limit   time.Duration
	hooks   bool // the products added from now on have a [hooks] table
}

// hookText is a hook that shows where it runs, or one that fails, as the system's own shell writes it.
func hookText(windows, failing bool) string {
	if failing {
		return "echo 'oops from beta'; exit 7" // both shells run this
	}
	if windows {
		return `Write-Output "hook in $(Split-Path -Leaf (Get-Location)) place=$env:FOMO_PLACE stdin=[$([Console]::In.ReadToEnd())] tools=$((Get-Command fomo-agents).Source) temp=$env:TEMP"`
	}
	return `echo "hook in $(basename "$PWD") place=$FOMO_PLACE stdin=[$(cat)] tools=$(command -v fomo-agents)"`
}

func newSetupEnv(t *testing.T, a *account) *setupEnv {
	t.Helper()
	e := &setupEnv{t: t, a: a, loginIn: map[string]error{}}
	e.tools = a.toolSet(nil)
	a.releaseWithAgents("one")
	srv := filepath.Join(a.root, "srv")
	e.base = "file://" + map[bool]string{true: "/", false: ""}[!strings.HasPrefix(filepath.ToSlash(srv), "/")] + filepath.ToSlash(srv)
	tgt := a.remote.Target
	tgt.Products, tgt.CloneFrom = map[string]string{}, map[string]string{}
	a.remote.Target = tgt
	return e
}

// product adds a product to the account's entry with its repository upstream. Its setup hook shows where it runs, or, failing, prints
// a line and exits 7; agents says whether its factory.toml has an [agents] table.
func (e *setupEnv) product(name string, agents, failing bool) {
	e.t.Helper()
	work := filepath.Join(e.a.root, "upstream-"+name)
	os.MkdirAll(work, 0o755)
	git(e.t, work, "init", "--quiet", "--initial-branch=main")
	toml := "# a product\n"
	if agents {
		toml += "[agents]\nharnesses = [\"claude\"]\n"
	}
	if e.hooks {
		toml += "[hooks]\n"
	}
	for file, text := range map[string]string{"factory.toml": toml, "hook-linux.txt": hookText(false, failing), "hook-windows.txt": hookText(true, failing)} {
		os.WriteFile(filepath.Join(work, file), []byte(text+"\n"), 0o644)
	}
	git(e.t, work, "add", ".")
	git(e.t, work, "commit", "--quiet", "-m", "one")
	bare := filepath.Join(e.a.root, "srv", "owner", name+".git")
	os.MkdirAll(filepath.Dir(bare), 0o755)
	git(e.t, work, "clone", "--quiet", "--bare", work, bare)
	e.entry(name)
}

// entry puts a product in the account's entry: its folder, and where its clone comes from.
func (e *setupEnv) entry(name string) {
	tgt := e.a.remote.Target
	tgt.Products[name] = filepath.Join(e.a.root, "work", name)
	tgt.CloneFrom[name] = "owner/" + name
	e.a.remote.Target = tgt
}

func (e *setupEnv) event(s string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, s)
}

// eventWriter turns what the set-up streams into one event for each line: a long line (a Windows hook's, with its temp folder)
// can arrive in more than one write, so the part of a line is kept until its end comes.
type eventWriter struct {
	e    *setupEnv
	rest *bytes.Buffer
}

func (w eventWriter) Write(p []byte) (int, error) {
	w.rest.Write(p)
	for {
		line, err := w.rest.ReadString('\n')
		if err != nil {
			w.rest.WriteString(line) // not a whole line yet
			return len(p), nil
		}
		if line = strings.TrimSpace(strings.ReplaceAll(line, "\r", "")); line != "" {
			w.e.event("out: " + line)
		}
	}
}

func (e *setupEnv) request(products ...string) target.SetupRequest {
	e.t.Helper()
	var named []target.Product
	for _, s := range products {
		p, err := target.ParseProduct(s)
		if err != nil {
			e.t.Fatal(err)
		}
		named = append(named, p)
	}
	return target.SetupRequest{
		Sessions: []string{fakeSession}, Remote: e.a.remote, Products: named, Install: e.a.request(e.tools), CloneBaseURL: e.base, HookLimit: e.limit,
		Login: func(_ context.Context, harness string) ([]string, error) {
			e.event("login " + harness)
			return nil, e.loginIn[harness]
		},
		Out: eventWriter{e, &bytes.Buffer{}}, Say: e.event,
	}
}

func (e *setupEnv) run(products ...string) (target.SetupResult, []string, error) {
	e.t.Helper()
	e.mu.Lock()
	e.events = nil
	e.mu.Unlock()
	res, err := target.Setup(context.Background(), e.request(products...))
	e.mu.Lock()
	defer e.mu.Unlock()
	return res, append([]string(nil), e.events...), err
}

// index is where the first event with the prefix is, or -1.
func index(events []string, prefix string) int {
	for i, ev := range events {
		if strings.HasPrefix(ev, prefix) {
			return i
		}
	}
	return -1
}

func (e *setupEnv) agentsLog() []string {
	data, _ := os.ReadFile(filepath.Join(e.a.remote.Target.Folder, "agents-state", "log"))
	return strings.Fields(strings.ReplaceAll(string(data), "\n", "\n"))
}

// releaseWithAgents is release with the fake fomo-agents (a copy of this test binary) as the Factory's program.
func (a *account) releaseWithAgents(text string) {
	self, err := os.Executable()
	if err != nil {
		a.t.Fatal(err)
	}
	body, err := os.ReadFile(self)
	if err != nil {
		a.t.Fatal(err)
	}
	a.release(text)
	var m struct {
		Tools map[string]struct {
			Files map[string]struct{ Name, SHA256 string }
		}
	}
	a.mu.Lock()
	manifest := a.files["download/"+suiteTag+"/manifest.json"]
	a.mu.Unlock()
	if err := json.Unmarshal(manifest, &m); err != nil {
		a.t.Fatal(err)
	}
	files := map[string]any{}
	for _, p := range []string{"linux-amd64", "windows-amd64"} {
		asset := "fomo-agents-" + p + "-" + text
		a.serve("download/"+suiteTag+"/"+asset, body)
		files[p] = map[string]string{"name": asset, "sha256": sum(body)}
	}
	tools := map[string]any{"fomo-agents": map[string]any{"version": "1.0.0", "files": files}}
	for name, t := range m.Tools {
		if name != "fomo-agents" {
			needs := map[string]any{}
			for p, f := range t.Files {
				needs[p] = map[string]string{"name": f.Name, "sha256": f.SHA256}
			}
			tools[name] = map[string]any{"version": "1.0.0", "files": needs}
		}
	}
	data, _ := json.Marshal(map[string]any{"suite": suiteTag, "tools": tools})
	a.serve("download/"+suiteTag+"/manifest.json", data)
}

func (e *setupEnv) cloned(name string) bool {
	_, err := os.Stat(filepath.Join(e.a.remote.Target.Products[name], ".git"))
	return err == nil
}

// fakeSession is the name of the program the tests play a running harness with: a real session on the machine that runs them is none
// of their business.
const fakeSession = "fomo-test-session"

// startSession runs a program named like a harness, as the account's own user: a copy of this binary that only sleeps.
func startSession(t *testing.T, name string) {
	t.Helper()
	self, _ := os.Executable()
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), name)
	if runtime.GOOS == "windows" {
		file += ".exe"
	}
	if err := os.WriteFile(file, data, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(file)
	cmd.Env = append(os.Environ(), "FOMO_FAKE_SLEEP=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	time.Sleep(200 * time.Millisecond)
}

// Claims 3 and 5, on each system: an account with nothing on it is set up in the decided order, every part of it a counted line, and
// each product's hook runs in its clone as a process of its own with FOMO_PLACE=target, no input and the launcher's path.
func TestAnAccountIsSetUpFromNothingInTheDecidedOrder(t *testing.T) {
	forEachSystem(t, func(t *testing.T, a *account) {
		e := newSetupEnv(t, a)
		e.product("alpha", true, false)
		e.product("beta", false, false)
		res, events, err := e.run()
		if err != nil || len(res.Failed) != 0 {
			t.Fatalf("set-up: %v, failed %q, events %q", err, res.Failed, events)
		}
		order := []string{"installed ", "host: ", "clone: owner/alpha cloned", "package: alpha: placed", "clone: owner/beta cloned", "git sign-in", "login opencode", "settings: changed", "out: hook in alpha", "out: hook in beta"}
		last := -1
		for _, prefix := range order {
			i := index(events, prefix)
			if i <= last {
				t.Errorf("%q is at %d, after %d: %q", prefix, i, last, events)
			}
			last = i
		}
		if index(events, "package: beta") >= 0 {
			t.Errorf("beta has no [agents] table: %q", events)
		}
		if got, want := events[len(events)-1], fmt.Sprintf("%d changes", res.Changes); got != want {
			t.Errorf("the last line is %q, want %q", got, want)
		}
		changes := 0
		for _, prefix := range []string{"installed ", "host: ", "clone: ", "package: ", "git sign-in: ", "settings: changed"} {
			for _, ev := range events {
				if strings.HasPrefix(ev, prefix) && !strings.Contains(ev, "nothing changed") {
					changes++
				}
			}
		}
		if changes != res.Changes {
			t.Errorf("%d change lines, %d counted: %q", changes, res.Changes, events)
		}
		place := "place=target stdin=[]"
		for _, name := range []string{"alpha", "beta"} {
			i := index(events, "out: hook in "+name)
			if i < 0 || !strings.Contains(events[i], place) || !strings.Contains(events[i], filepath.Join("tools", "bin", map[bool]string{true: "fomo-agents.exe", false: "fomo-agents"}[a.windows])) {
				t.Errorf("the hook of %s: %q", name, events)
			}
		}
		if a.windows {
			if i := index(events, "out: hook in alpha"); !strings.Contains(events[i], "temp="+filepath.Join(a.remote.Target.Folder, "tmp")) {
				t.Errorf("a Windows hook's temp folder: %q", events[i])
			}
		}
		if got := strings.Count(strings.Join(e.agentsLog(), " "), "settings"); got != 1 {
			t.Errorf("settings was run %d times", got)
		}
		// The account is made a Factory host by its own program, before the first package is placed (the file is the account's, so its own
		// `host set` can change it).
		log := strings.Join(e.agentsLog(), " ")
		if got := strings.Index(log, "host set --keep"); got < 0 || got > strings.Index(log, "install") {
			t.Errorf("the host file was not written before the package was placed: %q", log)
		}
	})
}

// Claims 6 and 7: a second run says "nothing changed" (the logins and the hooks still run, uncounted), and a run for one product
// writes the settings for every product of the entry the same, so the other's are as they were.
func TestASecondRunChangesNothingAndOneProductLeavesTheOthersSettings(t *testing.T) {
	forEachSystem(t, func(t *testing.T, a *account) {
		e := newSetupEnv(t, a)
		e.product("alpha", true, false)
		e.product("beta", false, false)
		if _, events, err := e.run(); err != nil {
			t.Fatal(err, events)
		}
		fetched, uploads := a.fetched(), a.uploads()
		settings := filepath.Join(a.remote.Target.Folder, "agents-state", "settings.txt")
		before, _ := os.ReadFile(settings)

		for _, products := range [][]string{nil, {"alpha"}} {
			res, events, err := e.run(products...)
			if err != nil || res.Changes != 0 || events[len(events)-1] != "nothing changed" {
				t.Fatalf("run for %v: %v, %d changes, events %q", products, err, res.Changes, events)
			}
			if index(events, "login opencode") < 0 || index(events, "out: hook in alpha") < 0 {
				t.Errorf("the login and the hook run every time: %q", events)
			}
			if got := index(events, "out: hook in beta") >= 0; got != (products == nil) {
				t.Errorf("run for %v: beta's hook ran: %v", products, got)
			}
			if a.fetched() != fetched || a.uploads() != uploads {
				t.Errorf("run for %v fetched %d and uploaded %d more", products, a.fetched()-fetched, a.uploads()-uploads)
			}
		}
		after, _ := os.ReadFile(settings)
		if string(after) != string(before) || !strings.Contains(string(after), "alpha") || !strings.Contains(string(after), "beta") {
			t.Errorf("the settings for the run of one product: %q, before %q", after, before)
		}
		if !e.cloned("beta") {
			t.Error("beta's clone is gone")
		}
	})
}

// Claim 1: each refusal comes before anything is sent or changed: a changed host key (nothing run), a missing clone with no known
// address, and git missing.
func TestEveryRefusalComesBeforeAnythingIsChanged(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the Linux target's scripts are run by sh on a Linux machine")
	}
	cases := []struct {
		name  string
		setup func(e *setupEnv) []string // returns the products to name
		want  string
		sent  bool // a command reached the target
	}{
		{"a changed host key", func(e *setupEnv) []string {
			_, e.a.remote.Target.HostKey = sshtest.NewKey(t) // another key than the one the target shows
			return nil
		}, "host key", false},
		{"a missing clone with no address", func(e *setupEnv) []string { delete(e.a.remote.Target.CloneFrom, "alpha"); return nil }, "nothing says where it comes from", true},
		{"git missing", func(e *setupEnv) []string { t := e.t; t.Setenv("PATH", t.TempDir()); return nil }, "git is missing", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := newAccount(t, config.Linux)
			e := newSetupEnv(t, a)
			e.product("alpha", true, false)
			products := c.setup(e)
			_, _, err := e.run(products...)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error %v, want one saying %q", err, c.want)
			}
			if sent := len(a.srv.Commands()) > 0; sent != c.sent {
				t.Errorf("commands reached the target: %v, want %v", sent, c.sent)
			}
			for _, folder := range []string{filepath.Join(a.remote.Target.Folder, "tools"), a.remote.Target.Products["alpha"]} {
				if _, statErr := os.Stat(folder); !errors.Is(statErr, os.ErrNotExist) {
					t.Errorf("%s exists after a refusal", folder)
				}
			}
		})
	}
}

// A named product the entry does not list is cloned into <folder>/<repo>, and its hook runs there; a listed product keeps its folder.
func TestAProductTheEntryDoesNotListIsClonedInTheTargetFolder(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the Linux target's scripts are run by sh on a Linux machine")
	}
	a := newAccount(t, config.Linux)
	e := newSetupEnv(t, a)
	e.product("alpha", false, false)
	e.product("ghost", false, false)
	delete(a.remote.Target.Products, "ghost") // only its clone_from stays
	res, events, err := e.run("ghost:.", "alpha:.")
	if err != nil || len(res.Failed) > 0 {
		t.Fatalf("set-up: %v, failed %v, events %q", err, res.Failed, events)
	}
	if _, err := os.Stat(filepath.Join(a.remote.Target.Folder, "ghost", ".git")); err != nil {
		t.Errorf("ghost is not cloned in the target's folder: %v", err)
	}
	if !e.cloned("alpha") {
		t.Error("alpha is not cloned in its listed folder")
	}
	if index(events, "out: hook in ghost") < 0 || index(events, "out: hook in alpha") < 0 {
		t.Errorf("both hooks should run: %q", events)
	}
	if _, ok := a.remote.Target.Products["ghost"]; ok {
		t.Error("the set-up changed the caller's entry")
	}
}

// Claim 2: with an install due, a Claude Code or OpenCode program of the account's user is found and named and the set-up is refused
// with nothing changed; with nothing due the same session stops nothing; another user's program is not found.
func TestAnInstallDueWhileASessionRunsIsRefusedAndNothingDueIsNot(t *testing.T) {
	forEachSystem(t, func(t *testing.T, a *account) {
		e := newSetupEnv(t, a)
		e.product("alpha", false, false)
		startSession(t, fakeSession)

		_, _, err := e.run()
		if err == nil || !strings.Contains(err.Error(), fakeSession+" (process ") || !strings.Contains(err.Error(), "nothing was changed") {
			t.Fatalf("an install due under a session: %v", err)
		}
		for _, folder := range []string{filepath.Join(a.remote.Target.Folder, "tools"), a.remote.Target.Products["alpha"]} {
			if _, statErr := os.Stat(folder); !errors.Is(statErr, os.ErrNotExist) {
				t.Errorf("%s exists after the refusal", folder)
			}
		}

		// The same account once it is up to date: the running session stops nothing.
		a.install(e.tools)
		if res, events, err := e.run(); err != nil || len(res.Failed) != 0 {
			t.Fatalf("nothing due, a session running: %v %q", err, events)
		}
		e.tools = a.toolSet(map[string]string{"rg": "1.0.1"})
		if _, _, err := e.run(); err == nil || !strings.Contains(err.Error(), "rg 1.0.1") {
			t.Errorf("a raised pin under a session: %v", err)
		}

		// Another user's program is no session of this account.
		name := "winlogon" // run by the system, not by this user (svchost has per-user services)
		if runtime.GOOS != "windows" {
			if name = foreignProgram(); name == "" {
				return
			}
		}
		if found, err := target.RunningNamed(context.Background(), a.remote, []string{name}); err != nil || len(found) != 0 {
			t.Errorf("another user's %s: %q, %v", name, found, err)
		}
	})
}

// foreignProgram is the name of a program some other user runs and this user does not ("" when none): Linux only.
func foreignProgram() string {
	me := fmt.Sprint(os.Getuid())
	own, foreign := map[string]bool{}, ""
	dirs, _ := filepath.Glob("/proc/[0-9]*")
	for _, d := range dirs {
		status, err := os.ReadFile(d + "/status")
		if err != nil {
			continue
		}
		var name, uid string
		for _, line := range strings.Split(string(status), "\n") {
			if v, ok := strings.CutPrefix(line, "Name:\t"); ok {
				name = v
			}
			if v, ok := strings.CutPrefix(line, "Uid:\t"); ok {
				uid = strings.Fields(v)[0]
			}
		}
		if uid == me {
			own[name] = true
		} else {
			foreign = name
		}
	}
	if own[foreign] {
		return ""
	}
	return foreign
}

// Claim 3: a failed install stops the command: no clone, no settings, no hook.
func TestAFailedInstallStopsTheCommandWithNothingElseDone(t *testing.T) {
	forEachSystem(t, func(t *testing.T, a *account) {
		e := newSetupEnv(t, a)
		e.product("alpha", true, false)
		d := e.tools[len(e.tools)-1].Linux // jq: a download that is the program itself
		if a.windows {
			d = e.tools[len(e.tools)-1].Windows
		}
		a.serve(strings.TrimPrefix(d.URL, a.url+"/"), []byte("tampered"))
		res, events, err := e.run()
		if err == nil || !strings.Contains(err.Error(), "sha256") {
			t.Fatalf("a wrong checksum: %v", err)
		}
		if e.cloned("alpha") || index(events, "out: ") >= 0 || index(events, "settings") >= 0 || res.Changes != 0 {
			t.Errorf("after a failed install: cloned %v, %d changes, %q", e.cloned("alpha"), res.Changes, events)
		}
	})
}

// Claim 4: a clone or a hook that fails stops that product only: the end names it (with the end of the hook's output), the others
// are set up, and a product whose clone failed has no hook run and no settings.
func TestAFailedCloneOrHookStopsThatProductOnly(t *testing.T) {
	forEachSystem(t, func(t *testing.T, a *account) {
		e := newSetupEnv(t, a)
		e.product("alpha", true, false)
		e.product("beta", false, true)
		e.product("gamma", false, false)
		e.a.remote.Target.CloneFrom["alpha"] = "owner/missing" // a repository that is not there
		res, events, err := e.run()
		if err != nil {
			t.Fatalf("a failed product is no failed command: %v", err)
		}
		if len(res.Failed) != 2 || !strings.HasPrefix(res.Failed[0], "alpha: ") || !strings.HasPrefix(res.Failed[1], "beta: ") || !strings.Contains(res.Failed[1], "oops from beta") ||
			!strings.Contains(res.Failed[1], "exit 7") {
			t.Fatalf("failed: %q", res.Failed)
		}
		if e.cloned("alpha") || !e.cloned("beta") || !e.cloned("gamma") {
			t.Errorf("clones: alpha %v beta %v gamma %v", e.cloned("alpha"), e.cloned("beta"), e.cloned("gamma"))
		}
		if index(events, "out: hook in gamma") < 0 || index(events, "out: hook in alpha") >= 0 {
			t.Errorf("gamma's hook must run and alpha's not: %q", events)
		}
		settings, _ := os.ReadFile(filepath.Join(a.remote.Target.Folder, "agents-state", "settings.txt"))
		if strings.Contains(string(settings), "alpha") || !strings.Contains(string(settings), "gamma") || !strings.Contains(string(settings), "beta") {
			t.Errorf("settings cover the clones that exist: %q", settings)
		}
	})
}

// Claim 8: a refused ChatGPT login is a failure named at the end, the Claude login is made in its place, and a missing Claude token
// is named as well; the hooks still ran.
func TestARefusedChatGPTLoginAndAMissingClaudeTokenAreNamedAtTheEnd(t *testing.T) {
	forEachSystem(t, func(t *testing.T, a *account) {
		e := newSetupEnv(t, a)
		e.product("alpha", false, false)
		e.loginIn["opencode"] = errors.New("the model login is refused: no route")
		req := e.request()
		req.ClaudeMissing = "no Claude token file is named"
		res, err := target.Setup(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Failed) != 2 || !strings.HasPrefix(res.Failed[0], "ChatGPT login: the model login is refused") || !strings.HasPrefix(res.Failed[1], "Claude token: ") {
			t.Fatalf("failed: %q", res.Failed)
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		if index(e.events, "login opencode") < 0 || index(e.events, "login claude") < index(e.events, "login opencode") || index(e.events, "out: hook in alpha") < 0 {
			t.Errorf("the Claude login in its place, then the hooks: %q", e.events)
		}
	})
}

// Claim 5: a hook has its clone as its folder, FOMO_PLACE=target, no input and the launcher's path, and one that runs past the limit
// is stopped with everything it started.
func TestAHookThatRunsPastItsLimitIsStoppedWithAllItStarted(t *testing.T) {
	forEachSystem(t, func(t *testing.T, a *account) {
		e := newSetupEnv(t, a)
		e.product("alpha", false, false)
		dir := a.remote.Target.Products["alpha"]
		os.MkdirAll(dir, 0o755)
		// fomo-agents of the account: a copy of this binary where the launcher's path finds it.
		self, _ := os.Executable()
		agents, _ := os.ReadFile(self)
		bin := filepath.Join(a.remote.Target.Folder, "tools", "bin")
		os.MkdirAll(bin, 0o755)
		name := map[bool]string{true: "fomo-agents.exe", false: "fomo-agents"}[a.windows]
		if err := os.WriteFile(filepath.Join(bin, name), agents, 0o755); err != nil {
			t.Fatal(err)
		}
		pidFile := filepath.Join(dir, "child.pid")
		hook := "sleep 300 & echo $! > child.pid; wait"
		if a.windows {
			hook = "$p = Start-Process -PassThru -WindowStyle Hidden -FilePath (Get-Process -Id $PID).Path -ArgumentList '-NoProfile', '-Command', 'Start-Sleep 300'; $p.Id | Set-Content child.pid; Start-Sleep 300"
		}
		os.WriteFile(filepath.Join(dir, "hook-"+runtime.GOOS+".txt"), []byte(hook), 0o644)

		start := time.Now()
		err := target.RunHook(context.Background(), target.HookRequest{Remote: a.remote, Pins: e.tools, Dir: dir, Limit: 3 * time.Second})
		if err == nil || !strings.Contains(err.Error(), "ran past its limit") || time.Since(start) > 60*time.Second {
			t.Fatalf("a hook past its limit: %v after %s", err, time.Since(start))
		}
		raw, rerr := os.ReadFile(pidFile)
		if rerr != nil {
			t.Fatal("the hook did not start its child:", rerr)
		}
		pid := strings.TrimSpace(strings.TrimPrefix(string(raw), "\xef\xbb\xbf"))
		for deadline := time.Now().Add(15 * time.Second); alive(pid); time.Sleep(200 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("the hook's child %s is still running", pid)
			}
		}
	})
}

// alive is whether a process is running (a zombie is not).
func alive(pid string) bool {
	if runtime.GOOS == "windows" {
		out, _ := exec.Command("tasklist", "/FI", "PID eq "+pid, "/NH").Output()
		return bytes.Contains(out, []byte(pid))
	}
	stat, err := os.ReadFile("/proc/" + pid + "/stat")
	if err != nil {
		return false
	}
	fields := strings.Fields(string(stat[bytes.LastIndexByte(stat, ')')+1:]))
	return len(fields) > 0 && fields[0] != "Z"
}

// A rerun fetches an existing clone with the caller-made token too: the account's git sign-in answers only after the product's
// setup hook has written the App's settings, and that hook runs after the clone. A clone with no known address is still fetched
// as it is, and is no refusal.
func TestARerunFetchesAnExistingCloneWithTheCallersToken(t *testing.T) {
	forEachSystem(t, func(t *testing.T, a *account) {
		e := newSetupEnv(t, a)
		e.product("alpha", false, false)
		e.product("beta", false, false)
		var mu sync.Mutex
		var asked []string
		req := e.request()
		req.CloneToken = func(_ context.Context, repo string) (string, error) {
			mu.Lock()
			defer mu.Unlock()
			asked = append(asked, repo)
			return "tok-" + repo, nil
		}
		if _, err := target.Setup(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		if strings.Join(asked, ",") != "owner/alpha,owner/beta" {
			t.Fatalf("first run: tokens for %q", asked)
		}
		asked = nil
		delete(e.a.remote.Target.CloneFrom, "beta") // no known address for a clone that is there
		req.Remote = e.a.remote
		if _, err := target.Setup(context.Background(), req); err != nil {
			t.Fatalf("an existing clone with no address is no refusal: %v", err)
		}
		if strings.Join(asked, ",") != "owner/alpha" {
			t.Errorf("rerun: tokens for %q, want the existing clone with an address only", asked)
		}
	})
}

// A listing of the account's programs that fails is a refusal, never "nothing running": Get-Process made to fail (an ssh logon of a
// standard user once had tasklist refused and read as an empty listing, so a running session went unseen).
func TestAWindowsListingThatFailsIsNotNothingRunning(t *testing.T) {
	pwsh, err := exec.LookPath("pwsh")
	if runtime.GOOS != "windows" || err != nil {
		t.Skip("the Windows listing is PowerShell 7 on Windows")
	}
	r := target.Remote{Target: config.Target{OS: config.Windows}}
	script := "function Get-Process { throw 'Access denied' }\n" + target.WindowsListing(r, []string{"claude"})
	out, err := exec.Command(pwsh, "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(out), "could not be listed: Access denied") {
		t.Fatalf("a failing Get-Process: %v %q", err, out)
	}
}

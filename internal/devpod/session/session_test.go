package session_test

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/session"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// podCall is a command or upload a pod was given.
type podCall struct {
	command, path string
	stdin         []byte
}

type fakePod struct {
	calls   []podCall
	factory string
}

func (p *fakePod) Exec(_ context.Context, command string, stdin []byte, out io.Writer) (int, error) {
	p.calls = append(p.calls, podCall{command: command, stdin: stdin})
	if strings.Contains(command, "project/factory.toml") {
		io.WriteString(out, p.factory)
	}
	return 0, nil
}

func (p *fakePod) Upload(_ context.Context, path string, data []byte) error {
	p.calls = append(p.calls, podCall{path: path, stdin: data})
	return nil
}

func (p *fakePod) running(substr string) *podCall {
	for i, c := range p.calls {
		if strings.Contains(c.command, substr) {
			return &p.calls[i]
		}
	}
	return nil
}

// fakeLocal is the caller's machine: the programs it has, and what each run is answered.
type fakeLocal struct {
	has  map[string]bool
	runs [][]string
	ans  func(argv []string) (int, string)
}

func (l *fakeLocal) Has(p string) bool { return l.has[p] }

func (l *fakeLocal) Run(_ context.Context, argv []string, _ time.Duration) (int, string, error) {
	l.runs = append(l.runs, argv)
	if l.ans == nil {
		return 0, "", nil
	}
	code, out := l.ans(argv)
	return code, out, nil
}

func (l *fakeLocal) ran(prefix ...string) []string {
	for _, r := range l.runs {
		if len(r) >= len(prefix) && strings.Join(r[:len(prefix)], " ") == strings.Join(prefix, " ") {
			return r
		}
	}
	return nil
}

var pod1 = devpod.Up{Name: "dev-pod-abcdef", Address: "203.0.113.5", Port: 22022, User: "agent", HostKey: "ssh-ed25519 AAAAhost", KnownHosts: "/home/me/known_hosts"}

func starter(t *testing.T, pod *fakePod, local *fakeLocal, task session.Task, sess config.Session) (session.Starter, *[]string) {
	t.Helper()
	var said []string
	return session.Starter{
		Config: config.Config{WorkUser: "agent", Repos: []string{"/home/agent/other", "/home/agent/project"}, ProjectConfig: "ci/dev-pod.toml", Session: &sess},
		Task:   task, Harness: "claude", KeyFile: "/home/me/key", Local: local, Sleep: func(time.Duration) {},
		Dial: func(devpod.Role, devpod.Access) devpod.Pod { return pod }, Say: func(w string) { said = append(said, w) },
	}, &said
}

// Claims 1 and 2: a plan that is not a slug, and a key not of the form ABC-123 or given without words, are refused; the
// plan's prompt and the quick fix's carry the Factory's words and the project's note, the pod is named by the plan or the
// key in lower case, and the owner's words are in the prompt as they were typed.
func TestPromptsNamesAndRefusals(t *testing.T) {
	for _, plan := range []string{"", "Bad Plan", "-x", "a/b", "a;b"} {
		if _, err := session.ForPlan(plan); err == nil {
			t.Errorf("the plan %q was accepted", plan)
		}
	}
	for _, c := range [][2]string{{"ABC123", "words"}, {"ABC-", "words"}, {"A B-1", "words"}, {"ABC-123", "  "}} {
		if _, err := session.ForQuickFix(c[0], c[1]); err == nil {
			t.Errorf("the key %q with words %q was accepted", c[0], c[1])
		}
	}
	plan, err := session.ForPlan("fomo-158-x")
	if err != nil {
		t.Fatal(err)
	}
	p := plan.Prompt("The project's own note.")
	for _, want := range []string{"Orchestrate the plan fomo-158-x", "efiongs-fomo-orchestration", "In Review already"} {
		if !strings.Contains(p, want) {
			t.Errorf("the plan's prompt lacks %q: %s", want, p)
		}
	}
	if !strings.HasSuffix(p, "\n\nThe project's own note.") || strings.HasSuffix(plan.Prompt(""), "\n") || plan.Name() != "fomo-158-x" {
		t.Errorf("the note is not after the prompt, or the name is wrong: %q", p)
	}
	words := `fix the "title" of $HOME and $(touch /tmp/x) it's`
	fix, err := session.ForQuickFix("abc-123", words)
	if err != nil {
		t.Fatal(err)
	}
	if q := fix.Prompt(""); fix.Name() != "abc-123" || !strings.Contains(q, "Make the quick fix for ABC-123 with the efiongs-fomo-quick-fix skill") || !strings.Contains(q, `The owner's word for it: "`+words+`".`) {
		t.Errorf("quick fix: name %q, prompt %q", fix.Name(), q)
	}
}

// Claims 2 and 3: the session starts in tmux over ssh when `hc` is not there, in the clone whose factory.toml names the
// project's file, with the launcher placed as root and the prompt as the work user's command input: the owner's words
// are in no command line. With `hc` it starts in Herdr (a machine, then a space and tab named for the plan when Herdr's
// window is there, else `hc run`), the host key held to the pinned file.
func TestTheSessionStartsInTmuxWithoutHcAndInHerdrWithIt(t *testing.T) {
	words := `a "b" $(touch /tmp/owned)`
	task, _ := session.ForQuickFix("ABC-7", words)
	factory := "[dev_pod]\nconfig = \"ci/dev-pod.toml\"\n"
	{
		pod, local := &fakePod{factory: factory}, &fakeLocal{}
		s, said := starter(t, pod, local, task, config.Session{ModelFile: "/home/agent/.model.env", Note: "note"})
		if err := s.Start(context.Background(), pod1); err != nil {
			t.Fatal(err)
		}
		var up *podCall
		for i, c := range pod.calls {
			if c.path == session.LauncherPath {
				up = &pod.calls[i]
			}
		}
		if up == nil || !strings.Contains(string(up.stdin), "clone='/home/agent/project'") || !strings.Contains(string(up.stdin), "model_file='/home/agent/.model.env'") {
			t.Fatalf("the launcher was not placed with its clone and model file: %+v", up)
		}
		prompt := pod.running("cat > ")
		if prompt == nil || string(prompt.stdin) != task.Prompt("note") || strings.Contains(prompt.command, "owned") {
			t.Fatalf("the prompt: %+v", prompt)
		}
		start := pod.running("tmux new-session")
		if start == nil || !strings.Contains(start.command, "tmux new-session -d -s 'abc-7' -c '/home/agent/project' '/usr/local/bin/fomo-session' 'claude'") || !strings.Contains(start.command, "'/usr/local/bin/fomo-session' 'claude'") || strings.Contains(start.command, "owned") {
			t.Fatalf("the tmux start: %+v", start)
		}
		if len(local.runs) != 0 || len(*said) != 1 || !strings.Contains((*said)[0], "tmux") || !strings.Contains((*said)[0], "StrictHostKeyChecking=yes") {
			t.Errorf("local runs %v, said %q", local.runs, *said)
		}
	}
	for _, notYet := range []string{ // Herdr's window is there, and it needs a moment to see the new machine
		`{"error":"no machine called dev-pod-abcdef"}`,
		`{"error":"dev-pod-abcdef is connecting"}`,
		`{"error":"This machine's layout is unavailable. Try again when it reconnects."}`,
	} {
		pod, local := &fakePod{factory: factory}, &fakeLocal{has: map[string]bool{"hc": true, "herdr-app": true}}
		tries := 0
		local.ans = func(argv []string) (int, string) {
			if argv[0] == "herdr-app" && tries == 0 {
				tries++
				return 1, notYet
			}
			return 0, ""
		}
		plan, _ := session.ForPlan("my-plan")
		s, said := starter(t, pod, local, plan, config.Session{})
		if err := s.Start(context.Background(), pod1); err != nil {
			t.Fatal(err)
		}
		add := local.ran("hc", "machine", "add")
		if add == nil || add[4] != "dev-pod-abcdef" || !strings.Contains(strings.Join(add, " "), "StrictHostKeyChecking=yes") || !strings.Contains(strings.Join(add, " "), "UserKnownHostsFile=/home/me/known_hosts") {
			t.Errorf("the machine add: %v", add)
		}
		var space []string
		for _, r := range local.runs {
			if r[0] == "herdr-app" {
				space = r
			}
		}
		if len(local.runs) != 3 || !strings.Contains(space[3], `"name":"my-plan"`) || !strings.Contains(space[3], `"tab":"my-plan"`) || !strings.Contains(space[3], `"/usr/local/bin/fomo-session","claude"`) || pod.running("tmux") != nil || !strings.Contains(strings.Join(*said, ""), "in Herdr's window") {
			t.Errorf("after %s: runs %v, said %q", notYet, local.runs, *said)
		}
	}
	{ // no window: `hc run` starts it in Herdr unseen
		pod, local := &fakePod{factory: factory}, &fakeLocal{has: map[string]bool{"hc": true}}
		s, said := starter(t, pod, local, task, config.Session{})
		if err := s.Start(context.Background(), pod1); err != nil {
			t.Fatal(err)
		}
		if run := local.ran("hc", "run"); run == nil || run[len(run)-2] != "/usr/local/bin/fomo-session" || !strings.Contains(strings.Join(*said, ""), "not shown in its window") {
			t.Errorf("hc run %v, said %q", run, *said)
		}
	}
	{ // no clone names the project's file: nothing is started
		pod, local := &fakePod{factory: "[dev_pod]\nconfig = \"other.toml\"\n"}, &fakeLocal{}
		s, _ := starter(t, pod, local, task, config.Session{})
		if err := s.Start(context.Background(), pod1); err == nil || !strings.Contains(err.Error(), "[dev_pod] config") || pod.running("tmux") != nil {
			t.Errorf("error %v", err)
		}
	}
}

// Claim 8: a project file that still sets `[session] command` has that command started as `command HARNESS` in the first of
// repos, its prompt where prompt_file says, and the Factory's launcher is not placed; a file with no [session] starts none
// and --no-session starts none.
func TestTheProjectsOwnSessionCommandStillStartsAndNoSessionTableStartsNone(t *testing.T) {
	if session.Wanted(config.Config{}, false) || session.Wanted(config.Config{Session: &config.Session{}}, true) || !session.Wanted(config.Config{Session: &config.Session{}}, false) {
		t.Error("Wanted: a session starts with a [session] table and without --no-session only")
	}
	pod, local := &fakePod{}, &fakeLocal{}
	plan, _ := session.ForPlan("p")
	s, _ := starter(t, pod, local, plan, config.Session{Command: "/home/agent/bin/own-launcher", PromptFile: "/home/agent/own/prompt.txt"})
	if err := s.Start(context.Background(), pod1); err != nil {
		t.Fatal(err)
	}
	start, prompt := pod.running("tmux new-session"), pod.running("cat > ")
	if start == nil || !strings.Contains(start.command, "-c '/home/agent/other' '/home/agent/bin/own-launcher' 'claude'") || prompt == nil || !strings.Contains(prompt.command, "cat > '/home/agent/own/prompt.txt'") {
		t.Errorf("start %+v, prompt %+v", start, prompt)
	}
	for _, c := range pod.calls {
		if c.path != "" || strings.Contains(c.command, "factory.toml") {
			t.Errorf("the Factory's launcher was placed or a factory.toml read: %+v", c)
		}
	}
}

type listing struct {
	pods []string
	err  error
}

func (l listing) List(context.Context, pool.ListIn) (pool.ListReply, error) {
	var r pool.ListReply
	for _, p := range l.pods {
		r.Pods = append(r.Pods, pool.PodView{Name: p, Kind: pool.KindDev})
	}
	return r, l.err
}

type records map[string]bool

func (r records) Save(string, devpod.Access) error  { return nil }
func (r records) Load(string) (devpod.Access, bool) { return devpod.Access{}, false }
func (r records) Delete(name string)                { delete(r, name) }
func (r records) Names() (names []string) {
	for n := range r {
		names = append(names, n)
	}
	return names
}

// Claim 5: Herdr forgets only the machines of dev pods that are gone: the pool no longer lists them and Herdr cannot reach
// them. A live pod's machine, the pod this run just brought up and a machine this machine kept no record of stay; a pool
// that does not answer forgets nothing.
func TestHerdrForgetsOnlyTheMachinesOfPodsThatAreGone(t *testing.T) {
	machines := `{"machines":[{"name":"live-pod","state":"unreachable"},{"name":"gone-pod","state":"unreachable"},{"name":"own-pod","state":"unreachable"},{"name":"reachable-gone","state":"ready"},{"name":"someone-elses","state":"unreachable"}]}`
	local := func() *fakeLocal {
		return &fakeLocal{has: map[string]bool{"hc": true}, ans: func(argv []string) (int, string) {
			if argv[2] == "ls" {
				return 0, machines
			}
			return 0, ""
		}}
	}
	recs := records{"live-pod": true, "gone-pod": true, "own-pod": true, "reachable-gone": true}
	l := local()
	notes := session.ForgetGone(context.Background(), devpod.Deps{Monitor: listing{pods: []string{"live-pod"}}, State: recs}, l, "own-pod")
	var removed []string
	for _, r := range l.runs {
		if r[2] == "rm" {
			removed = append(removed, r[3])
		}
	}
	if len(notes) != 0 || strings.Join(removed, ",") != "gone-pod" {
		t.Errorf("removed %v, notes %v", removed, notes)
	}
	if recs["gone-pod"] || recs["reachable-gone"] || !recs["live-pod"] || !recs["own-pod"] {
		t.Errorf("records left: %v", recs)
	}
	recs, l = records{"live-pod": true, "gone-pod": true}, local()
	session.ForgetGone(context.Background(), devpod.Deps{Monitor: listing{err: errors.New("no answer")}, State: recs}, l, "")
	if len(l.runs) != 0 || len(recs) != 2 {
		t.Errorf("a silent pool: runs %v, records %v", l.runs, recs)
	}
}

// Windows' quoting is the same on every build: CommandLine(true, ...) is asked for it wherever the tool runs.
func TestCommandLineQuotesTheWindowsWay(t *testing.T) {
	got := session.CommandLine(true, []string{"ssh", "a b", `say "x"`, `a b\`, ""})
	if want := `ssh "a b" "say \"x\"" "a b\\" ""`; got != want {
		t.Errorf("got %s want %s", got, want)
	}
}

// aged is records with a time each was written.
type aged struct {
	records
	at map[string]time.Time
}

func (a aged) Saved(name string) (time.Time, bool) { at, ok := a.at[name]; return at, ok }

// A record younger than the settle time stays, with its Herdr machine, although the pool does not list the pod yet (a
// concurrent `up`'s pod); an older one is forgotten.
func TestAYoungRecordIsNotForgottenButAnOldOneIs(t *testing.T) {
	l := &fakeLocal{has: map[string]bool{"hc": true}, ans: func(argv []string) (int, string) {
		if argv[2] == "ls" {
			return 0, `{"machines":[{"name":"young-pod","state":"unreachable"},{"name":"old-pod","state":"unreachable"}]}`
		}
		return 0, ""
	}}
	now := time.Now()
	recs := aged{records{"young-pod": true, "old-pod": true}, map[string]time.Time{"young-pod": now.Add(-time.Minute), "old-pod": now.Add(-devpod.RecordSettle - time.Minute)}}
	session.ForgetGone(context.Background(), devpod.Deps{Monitor: listing{}, State: recs}, l, "")
	var removed []string
	for _, r := range l.runs {
		if r[2] == "rm" {
			removed = append(removed, r[3])
		}
	}
	if strings.Join(removed, ",") != "old-pod" || !recs.records["young-pod"] || recs.records["old-pod"] {
		t.Errorf("removed %v, records %v", removed, recs.records)
	}
}

// A Mac keeps the known-hosts file under "Application Support", and ssh splits a bare value at the space: the line given to
// Herdr and the attach line both hold quotes for ssh inside the shell's own.
func TestAKnownHostsPathWithASpaceReachesSSHWhole(t *testing.T) {
	up := pod1
	up.KnownHosts = "/home/me/Application Support/known_hosts"
	want := `-o StrictHostKeyChecking=yes -o 'UserKnownHostsFile="/home/me/Application Support/known_hosts"' agent@203.0.113.5`
	task, _ := session.ForPlan("my-plan")
	for _, hc := range []bool{false, true} {
		local := &fakeLocal{has: map[string]bool{"hc": hc}}
		s, said := starter(t, &fakePod{factory: "[dev_pod]\nconfig = \"ci/dev-pod.toml\"\n"}, local, task, config.Session{})
		if err := s.Start(context.Background(), up); err != nil {
			t.Fatal(err)
		}
		line := strings.Join(*said, "")
		if hc {
			line = strings.Join(local.ran("hc", "machine", "add"), " ")
		}
		if !strings.Contains(line, want) {
			t.Errorf("with hc %v: %s does not hold %s", hc, line, want)
		}
	}
}

// The line a person pastes on Windows holds no escaped quote (PowerShell has no such escape), and PowerShell hands ssh the
// known-hosts path in one argument, in quotes ssh reads. Herdr's own line keeps the double quotes.
func TestTheWindowsAttachLinePastesIntoPowerShell(t *testing.T) {
	up := pod1
	up.KnownHosts = `C:\Users\Jane Doe\known_hosts`
	task, _ := session.ForPlan("my-plan")
	s, said := starter(t, &fakePod{factory: "[dev_pod]\nconfig = \"ci/dev-pod.toml\"\n"}, &fakeLocal{}, task, config.Session{})
	s.Windows = true
	if err := s.Start(context.Background(), up); err != nil {
		t.Fatal(err)
	}
	_, line, _ := strings.Cut(strings.Join(*said, ""), "attach with: ")
	want := `UserKnownHostsFile='C:/Users/Jane Doe/known_hosts'`
	if !strings.Contains(line, ` "`+want+`" `) || strings.Contains(line, `\"`) {
		t.Errorf("the attach line: %s", line)
	}
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skip("no PowerShell 7: its reading of the line is not tried")
	}
	out, err := exec.Command(pwsh, "-NoProfile", "-NonInteractive", "-Command", "function ssh { $args | ForEach-Object { \"$_\" } }; "+line).CombinedOutput()
	if err != nil || !slices.Contains(strings.Split(strings.ReplaceAll(string(out), "\r", ""), "\n"), want) {
		t.Errorf("PowerShell reads the line as %s (%v)", out, err)
	}
}

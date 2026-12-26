package landing

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// The scope's reserved keys; any other key is a group the merged commit's own table names.
const (
	Full      = "full"
	TestsOnly = "tests-only"
	None      = "none"
	// StaticOnly is the key of a retest that runs the static checks and no tests.
	StaticOnly = "static-only"
	// CardsOnly is the note of a `none` that is no table's doing.
	CardsOnly = "cards only"
	// FailedWords starts the reason of a scope that could not be worked out.
	FailedWords = "scope code failed"
)

// Scope is what a diff needs tested.
type Scope struct {
	Key       string
	Tests     []string // test files to run; empty when full (the whole suite runs)
	Uncovered string   // the first changed path no rule covers, or the reason a scope failed: both make it full
	Static    bool     // false only for `none`: no static checks either
	Note      string
	Pod       string // the kind of pod the scope's output names, as it gave it; "": none
}

// The kinds of pod a scope may name. With no word, or any other, the run rents a card pod.
const (
	PodGPU = "gpu"
	PodCPU = "cpu"
)

// podKind is whether the run rents a CPU pod, and what to say of a word that names no kind.
func (s Scope) podKind() (cpu bool, problem string) {
	switch s.Pod {
	case PodCPU:
		return true, ""
	case PodGPU, "":
		return false, ""
	}
	return false, fmt.Sprintf("The scope's pod %q is not %s or %s; renting a card pod.", s.Pod, PodGPU, PodCPU)
}

// keptEnvironment is all the scope code is given: what git and the common runtimes need, nothing from the job's own
// environment (its keys and tokens).
var keptEnvironment = []string{"PATH", "SYSTEMROOT", "HOME", "USERPROFILE", "XDG_CONFIG_HOME", "GIT_CONFIG_NOSYSTEM", "GIT_CONFIG_GLOBAL"}

type scopeFailed string

func (e scopeFailed) Error() string { return string(e) }

// contradiction is what a reserved key's output says that its meaning rules out, or "".
func contradiction(s Scope) string {
	switch {
	case s.Key == None && len(s.Tests) > 0:
		return "none with tests"
	case s.Key == None && s.Static:
		return "none with static checks"
	case s.Key == Full && len(s.Tests) > 0:
		return "full with tests"
	}
	return ""
}

// scopeArgv is the scope command: through sudo as the separate user where the host has one and the job is not it, as
// the job itself where there is none. As root with no such user it is refused: the branch's code never runs as root.
func (e Env) scopeArgv(base, merge string) ([]string, error) {
	argv := append(slices.Clone(e.Settings.ScopeCommand), base, merge)
	uid, has := e.Host.Lookup(e.Settings.ScopeUser)
	euid := e.Host.EUID()
	switch {
	case has && uid == 0:
		return nil, scopeFailed(fmt.Sprintf("%s is root, which the branch's code never runs as", e.Settings.ScopeUser))
	case !has && euid == 0:
		return nil, scopeFailed(fmt.Sprintf("running as root and there is no %s user to run the branch's code as", e.Settings.ScopeUser))
	case has && euid >= 0 && euid != uid:
		return append([]string{"sudo", "-n", "-H", "-u", e.Settings.ScopeUser}, argv...), nil
	}
	return argv, nil
}

func (e Env) cleanEnvironment() []string {
	env := []string{} // never nil, which a command takes as this process's own environment
	for _, name := range keptEnvironment {
		if value, ok := e.lookup(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}

// RunScopeCode is the scope the merged commit's own code works out for base..merge, run in tree.
func (e Env) RunScopeCode(ctx context.Context, tree, base, merge string) (Scope, error) {
	argv, err := e.scopeArgv(base, merge)
	if err != nil {
		return Scope{}, err
	}
	done := e.Run(ctx, Command{Argv: argv, Dir: tree, Env: e.cleanEnvironment(), Timeout: seconds(e.Settings.Limits.Scope)})
	switch {
	case done.Err != nil:
		return Scope{}, scopeFailed(done.Err.Error())
	case done.Code != 0:
		return Scope{}, scopeFailed(fmt.Sprintf("exit status %d: %s", done.Code, lastLine(done.Stderr)))
	}
	var out map[string]json.RawMessage // exact key names: a struct would take "KEY" for "key"
	var s Scope
	unreadable := json.Unmarshal([]byte(done.Stdout), &out) != nil || !isText(out["key"]) || !isText(out["uncovered"]) ||
		(string(out["static"]) != "true" && string(out["static"]) != "false")
	if unreadable || json.Unmarshal(out["key"], &s.Key) != nil || json.Unmarshal(out["uncovered"], &s.Uncovered) != nil {
		return Scope{}, scopeFailed("its output could not be read")
	}
	s.Static = string(out["static"]) == "true"
	tests, ok := stringList(out["tests"])
	if !ok {
		return Scope{}, scopeFailed("its output could not be read")
	}
	s.Tests = tests
	for _, test := range s.Tests {
		if test == "" || strings.IndexFunc(test, unicode.IsSpace) >= 0 { // the pod splits the list on whitespace
			return Scope{}, scopeFailed("its output could not be read")
		}
	}
	if raw := out["pod"]; len(raw) > 0 && string(raw) != "null" && json.Unmarshal(raw, &s.Pod) != nil {
		s.Pod = string(raw) // no text: an unknown word, which the run says
	}
	if problem := contradiction(s); problem != "" {
		return Scope{}, scopeFailed("its output contradicts itself: " + problem)
	}
	return s, nil
}

// covered is the scope, or full when it names an uncovered path, whatever its key.
func covered(s Scope) Scope {
	if s.Uncovered != "" {
		return Scope{Key: Full, Uncovered: s.Uncovered, Static: true, Pod: s.Pod}
	}
	return s
}

// withFloor is the host's own rule: a diff touching the scope's rules is never `none` and always runs their tests,
// whatever the merged commit's table says. The floor is this host's setting, never read from the merged commit.
func (e Env) withFloor(s Scope, changed []string) Scope {
	if s.Key == Full || !slices.ContainsFunc(changed, func(p string) bool { return matchAny(e.Settings.FloorPaths, p) }) {
		return s
	}
	if s.Key == None {
		s.Key = TestsOnly
	}
	tests := slices.Clone(s.Tests)
	for _, t := range e.Settings.FloorTests {
		if !slices.Contains(tests, t) {
			tests = append(tests, t)
		}
	}
	slices.Sort(tests)
	return Scope{Key: s.Key, Tests: tests, Uncovered: s.Uncovered, Static: true, Note: s.Note, Pod: s.Pod}
}

// cardsOnly says whether the diff only modifies existing cards: every changed path is a card and git's own status
// for each is M with the same mode before and after (an add, delete, rename or mode change is not). No change at all
// counts only on an audit branch.
func (e Env) cardsOnly(ctx context.Context, tree, revisions, branch string, changed []string) (bool, error) {
	if len(changed) == 0 {
		prefix := e.Settings.AuditBranchPrefix
		return prefix != "" && strings.HasPrefix(branch, prefix), nil
	}
	for _, path := range changed {
		if !matchAny(e.Settings.CardPaths, path) || matchAny(e.Settings.CardExcept, path) {
			return false, nil
		}
	}
	code, text := e.git(ctx, tree, "diff", "--raw", "-z", "--no-renames", "--no-abbrev", revisions)
	if code != 0 {
		return false, scopeFailed("could not read the diff's changes: " + text)
	}
	fields := strings.Split(text, "\x00")
	for i := 0; i < len(fields); i += 2 {
		if header := strings.Fields(fields[i]); len(header) > 0 && !(len(header) == 5 && header[0][1:] == header[1] && header[4] == "M") {
			return false, nil
		}
	}
	return true, nil
}

// glob turns a path glob into a regexp: * stays inside a folder, ** crosses folders, ? is one character.
func glob(pattern string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	runes := []rune(pattern)
	for i := 0; i < len(runes); i++ {
		switch c := runes[i]; {
		case c == '*' && i+1 < len(runes) && runes[i+1] == '*':
			b.WriteString(".*")
			i++
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	return regexp.MustCompile(b.String() + "$")
}

func matchAny(patterns []string, path string) bool {
	return slices.ContainsFunc(patterns, func(p string) bool { return glob(p).MatchString(path) })
}

// readScript is the start script as ref has it, "" when it cannot be read or is empty. Only read, never run.
func (e Env) readScript(ctx context.Context, repo, ref string) string {
	if code, text := e.git(ctx, repo, "show", ref+":"+e.Settings.StartScript); code == 0 && text != "" {
		return text + "\n"
	}
	return ""
}

// releaseScript is the installed release's own copy, the last resort when no commit's could be read.
func (e Env) releaseScript() string {
	data, err := os.ReadFile(filepath.Join(e.Release, filepath.FromSlash(e.Settings.StartScript)))
	if err != nil {
		return ""
	}
	return string(data)
}

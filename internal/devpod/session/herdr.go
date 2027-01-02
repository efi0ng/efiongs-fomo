package session

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
	"github.com/efi0ng/efiongs-fomo/internal/sshopt"
)

const (
	hcWithin    = 20 * time.Second // a pod that does not answer must not hang a drop
	windowTries = 30               // Herdr's window may take this many seconds to see a machine just added
)

var (
	notThere    = regexp.MustCompile(`(?i)no such|not found|unknown`)
	notYetKnown = regexp.MustCompile(`no machine called|is connecting|layout is unavailable`)
)

// MachineName is the pod as Herdr's machine: names are at most 32 characters, and the end of a pod's name is its own.
func MachineName(pod string) string {
	if len(pod) > 32 {
		pod = pod[len(pod)-32:]
	}
	return strings.TrimLeft(pod, "-_")
}

// hcReason is what `hc` or `herdr-app` gave as its reason (its errors are JSON), else the end of its output.
func hcReason(text string) string {
	var e struct {
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal([]byte(text), &e) == nil && len(e.Error) > 0 {
		var s string
		var o struct{ Message string }
		if json.Unmarshal(e.Error, &s) == nil {
			return s
		}
		if json.Unmarshal(e.Error, &o) == nil && o.Message != "" {
			return o.Message
		}
	}
	text = strings.TrimSpace(text)
	if len(text) > 200 {
		text = text[len(text)-200:]
	}
	return text
}

// CommandLine is argv as one line for `hc machine add --via`: Windows' own quoting there, sh's elsewhere.
func CommandLine(windows bool, argv []string) string {
	quoted := make([]string, len(argv))
	for i, a := range argv {
		if windows {
			quoted[i] = winQuote(a)
		} else if a == "" || strings.ContainsAny(a, " \t\n'\"\\$`&|;<>()*?[]{}!") {
			quoted[i] = podssh.Quote(a)
		} else {
			quoted[i] = a
		}
	}
	return strings.Join(quoted, " ")
}

// PasteLine is argv as a line for a person to paste into a terminal: on Windows, one that cmd and PowerShell read alike.
func PasteLine(windows bool, argv []string) string {
	if windows {
		argv = slices.Clone(argv)
		for i := range argv {
			argv[i] = sshopt.ForWindowsPaste(argv[i])
		}
	}
	return CommandLine(windows, argv)
}

// herdr puts the pod in Herdr as a machine and the session in a space and tab named for the task, in Herdr's window where
// there is one; where there is none, the session runs in Herdr unseen and the words say why.
func (s Starter) herdr(ctx context.Context, machine string, ssh []string, clone, launcher string) (string, error) {
	if code, out, err := s.Local.Run(ctx, []string{"hc", "machine", "add", "--name", machine, "--via", CommandLine(s.Windows, ssh), "--install"}, 5*time.Minute); err != nil || code != 0 {
		return "", fmt.Errorf("hc machine add refused (%s)", reason(out, err))
	}
	unseen := "herdr-app is not installed"
	if s.Local.Has("herdr-app") {
		space, _ := json.Marshal(map[string]any{"name": s.Task.Name(), "tab": s.Task.Name(), "machine": machine, "folder": clone, "argv": []string{launcher, s.Harness}, "focus": false})
		var code int
		var out string
		var err error
		for try := 0; ; try++ {
			code, out, err = s.Local.Run(ctx, []string{"herdr-app", "do", "space.new", string(space)}, 2*time.Minute)
			if err == nil && code == 0 {
				return fmt.Sprintf("session in Herdr's window, as %s on machine %s", s.Task.Name(), machine), nil
			}
			if err != nil || !notYetKnown.MatchString(out) || try >= windowTries {
				break
			}
			s.Sleep(time.Second) // the window has not taken in the new machine yet
		}
		unseen = reason(out, err)
	}
	code, out, err := s.Local.Run(ctx, []string{"hc", "run", "--json", "--bg", "--on", machine, "--name", "session", "--cwd", clone, "--no-parent", "--outlive-parent", "--", launcher, s.Harness}, 2*time.Minute)
	if err != nil || code != 0 {
		return "", fmt.Errorf("hc run refused (%s); the machine %s is in Herdr", reason(out, err), machine)
	}
	var ran struct{ Address string }
	if json.Unmarshal([]byte(out), &ran) != nil || ran.Address == "" {
		ran.Address = machine
	}
	return fmt.Sprintf("session in Herdr on machine %s: %s, not shown in its window (%s)", machine, ran.Address, unseen), nil
}

func reason(out string, err error) string {
	if err != nil {
		return err.Error()
	}
	return hcReason(out)
}

// Forget makes Herdr forget a pod's machine, after the pod was removed. A missing `hc` or machine is no failure; the note
// says what else went wrong ("" when nothing did).
func Forget(ctx context.Context, l Local, pod string) string {
	if !l.Has("hc") {
		return ""
	}
	machine := MachineName(pod)
	code, out, err := l.Run(ctx, []string{"hc", "machine", "rm", machine}, hcWithin)
	switch {
	case err != nil:
		return fmt.Sprintf("Herdr's machine %s was not forgotten in %s; remove it with `hc machine rm %s`", machine, hcWithin, machine)
	case code == 0 || notThere.MatchString(out):
		return ""
	}
	return fmt.Sprintf("Herdr's machine %s was not forgotten (%s)", machine, hcReason(out))
}

// ForgetGone makes Herdr forget the machines of the dev pods this machine kept a record of and the pool no longer lists,
// when Herdr cannot reach them, and drops those records. Nothing happens when the pool cannot say which pods are live, so
// a live pod is never forgotten; own is the pod this run just brought up, which the pool may not list yet. The notes are
// what went wrong.
func ForgetGone(ctx context.Context, d devpod.Deps, l Local, own string) []string {
	gone, err := devpod.Gone(ctx, d)
	if err != nil {
		return nil
	}
	var notes []string
	unreachable := map[string]bool{}
	if l.Has("hc") && len(gone) > 0 {
		var ls struct {
			Machines []struct{ Name, State string }
		}
		if code, out, err := l.Run(ctx, []string{"hc", "machine", "ls", "--json"}, hcWithin); err == nil && code == 0 && json.Unmarshal([]byte(out), &ls) == nil {
			for _, m := range ls.Machines {
				unreachable[m.Name] = m.State == "unreachable"
			}
		}
	}
	for _, name := range gone {
		if name == own {
			continue
		}
		if unreachable[MachineName(name)] {
			if note := Forget(ctx, l, name); note != "" {
				notes = append(notes, note)
				continue
			}
		}
		d.State.Delete(name)
	}
	return notes
}

// OpenTab runs argv (a terminal on a machine that is no pod: an ssh line) in a Herdr space and tab named for the task, in
// Herdr's window; where `herdr-app` is not installed it says the line that starts the session by hand.
func OpenTab(ctx context.Context, l Local, name string, argv []string, windows bool) (string, error) {
	if !l.Has("herdr-app") {
		return "herdr-app is not installed; run in a terminal: " + PasteLine(windows, argv), nil
	}
	space, _ := json.Marshal(map[string]any{"name": name, "tab": name, "argv": argv, "focus": false})
	code, out, err := l.Run(ctx, []string{"herdr-app", "do", "space.new", string(space)}, 2*time.Minute)
	if err != nil || code != 0 {
		return "", fmt.Errorf("herdr-app space.new refused (%s)", reason(out, err))
	}
	return fmt.Sprintf("session in Herdr's window, as %s", name), nil
}

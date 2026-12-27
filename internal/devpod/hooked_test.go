package devpod_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/target"
)

const cloneSecret = "ghs_clone-token-0123"

// workCalls are the commands the work user ran, in order.
func workCalls(r *rig) []string {
	var out []string
	for _, c := range r.pod.calls {
		if strings.HasPrefix(c.command, "setpriv --reuid=agent") {
			out = append(out, c.command)
		}
	}
	return out
}

// Claim 1: a project file with [commands] setup runs the same commands as origin/main's `up`, in the same order. The list is
// written by hand from that code: the set-up, the update, the look for claude
// that FOMO-454 added, then the read of the clone's factory.toml for the package.
func TestAProjectWithCommandsSetupRunsTheSameCommandsAsBefore(t *testing.T) {
	r := newRig()
	if _, err := devpod.Bring(context.Background(), r.deps(), r.cfg, devpod.UpRequest{Plan: "p1", Harness: "claude", Latest: true, PublicKey: callerKey}); err != nil {
		t.Fatal(err)
	}
	const who = `setpriv --reuid=agent --regid=agent --init-groups env HOME="$(getent passwd agent | cut -d: -f6)" USER=agent LOGNAME=agent `
	want := []string{
		who + `bash -c 'cd "$HOME" && timeout -s INT 600 bash -c '\''setup-cmd'\'' 2>&1'`,
		who + `bash -c 'cd "$HOME" && timeout -s INT 300 bash -c '\''update-claude'\'' 2>&1'`,
		who + `bash -c 'cd "$HOME" && timeout -s INT 60 bash -c '\''PATH=/opt/agent-tools/bin:$PATH; command -v claude >/dev/null'\'' 2>&1'`,
		who + `bash -c 'cd "$HOME" && timeout -s INT 60 bash -c '\''[ ! -f '\''\'\'''\''/home/agent/project/factory.toml'\''\'\'''\'' ] || cat '\''\'\'''\''/home/agent/project/factory.toml'\''\'\'''\'''\'' 2>&1'`,
	}
	if got := workCalls(r); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the work user ran\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// hookRig is a project with no [commands] setup, two clones and a stub clone and sign-in that are the account's own code.
func hookRig(t *testing.T) (*rig, devpod.Deps) {
	r := newRig()
	r.cfg.Commands.Setup = ""
	r.cfg.Repos = []string{"/home/agent/work/first", "/home/agent/work/second"}
	r.cfg.CloneFrom = map[string]string{"first": "acme/first", "second": "acme/second"}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "fomo-agents"), []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.pod.on = func(c call) (int, string, error) {
		if c.command == "uname -m" {
			return 0, "x86_64\n", nil
		}
		return 0, "", nil
	}
	d := r.deps()
	d.ToolsDir = dir
	d.PodSetup = &devpod.PodSetup{
		Token: func(context.Context, string) (string, error) { return cloneSecret, nil },
		Clone: func(ctx context.Context, run devpod.Runner, address, dir, token string) (string, error) {
			return target.Clone(ctx, target.CloneRequest{Run: run, Repo: address, Dir: dir, Token: token})
		},
		SignIn: func(ctx context.Context, run devpod.Runner, clones []string) ([]string, error) {
			return target.SignIn(ctx, target.SignInRequest{Run: run, Clones: clones})
		},
	}
	return r, d
}

// failing makes the commands that hold substr exit 1 with the output, the rest as hookRig answers.
func failing(r *rig, substr, out string) {
	base := r.pod.on
	r.pod.on = func(c call) (int, string, error) {
		if strings.Contains(c.command, substr) {
			return 1, out, nil
		}
		return base(c)
	}
}

func bringHooked(r *rig, d devpod.Deps) (devpod.Up, error) {
	return devpod.Bring(context.Background(), d, r.cfg, devpod.UpRequest{Plan: "p1", Harness: "claude", PublicKey: callerKey})
}

func indexOf(calls []string, parts ...string) int {
	for i, c := range calls {
		ok := true
		for _, p := range parts {
			ok = ok && strings.Contains(c, p)
		}
		if ok {
			return i
		}
	}
	return -1
}

// Claims 2, 5 and 6: without [commands] setup the work user clones each repo in full, places the package, writes the
// settings, then runs each clone's hook in the order of repos with FOMO_PLACE=pod; the clone token is the clone's input only.
func TestWithoutCommandsSetupTheHookRunsInItsCloneAfterTheCloneThePackageAndTheSettings(t *testing.T) {
	r, d := hookRig(t)
	if _, err := bringHooked(r, d); err != nil {
		t.Fatal(err)
	}
	got := workCalls(r)
	idx := map[string]int{
		"clone first":  indexOf(got, "'clone'", "acme/first.git"),
		"clone second": indexOf(got, "'clone'", "acme/second.git"),
		"signin":       indexOf(got, "--global"),
		"settings":     indexOf(got, "fomo-agents settings --temp /tmp --clone", "/home/agent/work/first", "/home/agent/work/second"),
		"hook first":   indexOf(got, "FOMO_PLACE=pod", "cd", "/home/agent/work/first"),
		"hook second":  indexOf(got, "FOMO_PLACE=pod", "cd", "/home/agent/work/second"),
	}
	last := -1
	for _, k := range []string{"clone first", "clone second", "signin", "settings", "hook first", "hook second"} {
		if idx[k] < 0 || idx[k] <= last {
			t.Fatalf("%s is at %d after %d: %v\n%s", k, idx[k], last, idx, strings.Join(got, "\n"))
		}
		last = idx[k]
	}
	if len(r.pod.with(func(c call) bool { return c.command == "upload /usr/local/bin/fomo-agents" })) != 1 {
		t.Error("fomo-agents was not placed before the hooks ran")
	}
	for _, c := range got[idx["clone first"]:] { // full clones: nothing shallow or single-branch
		if strings.Contains(c, "--depth") || strings.Contains(c, "--single-branch") {
			t.Errorf("a shallow clone: %s", c)
		}
	}
	for _, c := range r.pod.calls { // claim 5
		if strings.Contains(c.command, cloneSecret) {
			t.Errorf("the clone token is in a command: %s", c.command)
		}
	}
	if len(r.pod.with(func(c call) bool { return strings.Contains(string(c.stdin), cloneSecret) })) == 0 {
		t.Error("the clone token did not reach the clone as its input")
	}
}

// Claim 3: a failed hook, a failed clone, a package that cannot be placed and a stage past its time each remove the pod and
// name the set-up, and a clone's own failure message holds no token.
func TestAFailedOrSlowHookSetUpRemovesThePodAndNamesTheStage(t *testing.T) {
	for name, c := range map[string]struct {
		break_ func(r *rig, d *devpod.Deps)
		want   string
	}{
		"hook":    {func(r *rig, _ *devpod.Deps) { failing(r, "hook setup", "boom") }, "failed (exit 1)"},
		"clone":   {func(r *rig, _ *devpod.Deps) { failing(r, "'clone'", "fatal: bad "+cloneSecret) }, "the clone of /home/agent/work/first failed"},
		"package": {func(_ *rig, d *devpod.Deps) { d.ToolsDir = t.TempDir(); d.Suite = "(devel)" }, "could not be placed"},
		"slow clone": {func(r *rig, d *devpod.Deps) {
			r.cfg.SetupSeconds = 1
			d.PodSetup.Clone = func(ctx context.Context, _ devpod.Runner, _, _, _ string) (string, error) {
				<-ctx.Done()
				return "", ctx.Err()
			}
		}, "ran past 1 s"},
	} {
		t.Run(name, func(t *testing.T) {
			r, d := hookRig(t)
			start := time.Now()
			c.break_(r, &d)
			_, err := bringHooked(r, d)
			if err == nil || !strings.Contains(err.Error(), "at set-up") || !strings.Contains(err.Error(), "dev-pod-1 was removed") || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("the error is %v", err)
			}
			if strings.Contains(err.Error(), cloneSecret) {
				t.Errorf("the token is in the error: %v", err)
			}
			if len(r.pool.releases) != 1 || !r.pool.releases[0].Remove || r.pool.renews != 0 {
				t.Errorf("releases %+v, renews %d", r.pool.releases, r.pool.renews)
			}
			if time.Since(start) > 10*time.Second {
				t.Error("the stage did not end at its time")
			}
		})
	}
}

// Claim 4 and decision 13: what `up` can know is refused before anything is rented.
func TestAHookRouteRefusesBeforeRentingWhatItCanKnow(t *testing.T) {
	for name, c := range map[string]struct {
		break_ func(r *rig, d *devpod.Deps)
		want   string
	}{
		"no address":  {func(r *rig, _ *devpod.Deps) { r.cfg.CloneFrom = map[string]string{"first": "acme/first"} }, "no known address"},
		"home folder": {func(r *rig, _ *devpod.Deps) { r.cfg.Repos = []string{"/home/agent/first"} }, "directly in the work user's home folder"},
		"no PodSetup": {func(_ *rig, d *devpod.Deps) { d.PodSetup = nil }, "cannot clone"},
		"token refused": {func(_ *rig, d *devpod.Deps) {
			d.PodSetup.Token = func(context.Context, string) (string, error) { return "", os.ErrPermission }
		}, "nothing was rented"},
	} {
		t.Run(name, func(t *testing.T) {
			r, d := hookRig(t)
			c.break_(r, &d)
			_, err := bringHooked(r, d)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("the error is %v", err)
			}
			if len(r.pool.requests) != 0 || len(r.pod.calls) != 0 {
				t.Errorf("something was rented or run: %d requests, %d calls", len(r.pool.requests), len(r.pod.calls))
			}
		})
	}
}

// Claim 3: a clone whose factory.toml has a [hooks] table gets its hooks after every clone's setup hook, and a refusal
// removes the pod. A clone without the table gets none.
func TestTheHooksAreTurnedOnAfterEveryCloneSSetupHook(t *testing.T) {
	table := func(r *rig) {
		base := r.pod.on
		r.pod.on = func(c call) (int, string, error) {
			if strings.Contains(c.command, "|| cat") && strings.Contains(c.command, "/work/first/factory.toml") {
				return 0, "[hooks]\n", nil
			}
			return base(c)
		}
	}
	r, d := hookRig(t)
	table(r)
	if _, err := bringHooked(r, d); err != nil {
		t.Fatal(err)
	}
	got := workCalls(r)
	on := indexOf(got, "/work/first/.fomo-bin/fomo", "hooks on")
	if on < 0 || on < indexOf(got, "FOMO_PLACE=pod", "/home/agent/work/second") || indexOf(got, "hooks on", "/work/second") >= 0 {
		t.Fatalf("hooks on is call %d:\n%s", on, strings.Join(got, "\n"))
	}

	r, d = hookRig(t)
	table(r)
	failing(r, "hooks on", "hooks: core.hooksPath is set")
	_, err := bringHooked(r, d)
	if err == nil || !strings.Contains(err.Error(), "at hooks") || !strings.Contains(err.Error(), "core.hooksPath is set") || !strings.Contains(err.Error(), "was removed") {
		t.Fatalf("the error is %v", err)
	}

	// setup_seconds bounds this stage too: once it is spent, no further clone's hooks are turned on.
	r, d = hookRig(t)
	r.cfg.SetupSeconds = 1
	base := r.pod.on
	r.pod.on = func(c call) (int, string, error) {
		if strings.Contains(c.command, "|| cat") && strings.Contains(c.command, "/factory.toml") {
			return 0, "[hooks]\n", nil
		}
		if strings.Contains(c.command, "hooks on") {
			time.Sleep(1100 * time.Millisecond)
		}
		return base(c)
	}
	_, err = bringHooked(r, d)
	if err == nil || !strings.Contains(err.Error(), "at hooks") || !strings.Contains(err.Error(), "ran past 1 s") || indexOf(workCalls(r), "hooks on", "/work/second") >= 0 {
		t.Fatalf("the error is %v", err)
	}
}

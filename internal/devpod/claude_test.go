package devpod_test

import (
	"context"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
)

// Claims: on both set-up routes a Claude Code session looks for claude after the set-up hook and --latest, and a pod
// without it is removed before the session starts, naming install-claude-code; an OpenCode session never looks.
func TestAPodWithoutClaudeCodeRefusesAClaudeSessionAfterTheSetUpAndTheUpdate(t *testing.T) {
	for _, hooked := range []bool{false, true} {
		for _, harness := range []string{"claude", "opencode"} {
			r, d := hookRig(t)
			r.cfg.Commands.Update["opencode"] = "update-opencode"
			last := []string{"hook setup", "/home/agent/work/second"}
			if !hooked {
				r.cfg.Commands.Setup, last = "setup-cmd", []string{"setup-cmd"}
			}
			pod := r.pod.on
			r.pod.on = func(c call) (int, string, error) {
				if strings.Contains(c.command, "command -v claude") {
					return 1, "", nil
				}
				return pod(c)
			}
			started := 0
			d.Start = func(context.Context, devpod.Up) error { started++; return nil }
			_, err := devpod.Bring(context.Background(), d, r.cfg, devpod.UpRequest{Plan: "p1", Harness: harness, Latest: true, PublicKey: callerKey})
			calls := workCalls(r)
			check := indexOf(calls, "command -v claude")
			if harness == "opencode" {
				if err != nil || check >= 0 || started != 1 || len(r.pool.releases) != 0 {
					t.Errorf("hooked %v, opencode: err %v, check at %d, %d sessions, releases %+v", hooked, err, check, started, r.pool.releases)
				}
				continue
			}
			if check < indexOf(calls, last...) || check < indexOf(calls, "update-claude") {
				t.Errorf("hooked %v: the check is at %d, before the set-up or the update:\n%s", hooked, check, strings.Join(calls, "\n"))
			}
			if err == nil || !strings.HasPrefix(err.Error(), "at set-up: ") || !strings.Contains(err.Error(), "install-claude-code") || !strings.Contains(err.Error(), "dev-pod-1 was removed") || strings.Contains(err.Error(), "\n") {
				t.Errorf("hooked %v: the refusal is %v", hooked, err)
			}
			if started != 0 || r.pool.renews != 0 || len(r.pool.releases) != 1 || !r.pool.releases[0].Remove {
				t.Errorf("hooked %v: %d sessions, %d renews, releases %+v", hooked, started, r.pool.renews, r.pool.releases)
			}
		}
	}
}

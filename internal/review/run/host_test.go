package run_test

import (
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/review/run"
)

// The review's pod is made a Factory host, as root, before the project's setup runs: the daemon's release when the daemon asked
// for the review, else (a review run from someone's own account) a file with no package line, so the pod takes the Factory's range.
func TestTheReviewsPodIsMadeAFactoryHostBeforeSetupWithTheDaemonsReleaseOnlyWhenTheDaemonAsked(t *testing.T) {
	for name, c := range map[string]struct{ pkg, want string }{
		"the daemon's review":         {"v0.20261225.1", `package = "v0.20261225.1"`},
		"a review from someone's own": {"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.job.HostPackage = c.pkg
			if code, _ := r.run(); code != run.ExitRan {
				t.Fatalf("exit %d: %s", code, r.output())
			}
			host, setup := -1, -1
			for i, cmd := range r.pod.cmds {
				switch kindOf(cmd) {
				case "host":
					host = i
					if !strings.Contains(cmd, "/etc/efiongs-fomo/host.toml") || strings.HasPrefix(cmd, "setpriv") {
						t.Errorf("the host file is not the machine-wide one, as root: %.200s", cmd)
					}
					if got := r.pod.stdins[i]; strings.Contains(got, "package =") != (c.want != "") || !strings.Contains(got, c.want) {
						t.Errorf("the host file says %q, want the line %q", got, c.want)
					}
				case "setup":
					setup = i
				}
			}
			if host < 0 || setup < 0 || host > setup {
				t.Errorf("the host file was written at command %d and the setup ran at %d", host, setup)
			}
		})
	}
}

package landing

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A pod the daemon rents is made a Factory host that takes the daemon's own release, as root, in the machine-wide place and before
// the first product script (the start script) is put on the pod or run: the product's own install there, whichever user runs it,
// then places what the daemon has checked.
func TestAPodTheDaemonRentsIsMadeAHostOfTheDaemonsReleaseBeforeTheStartScript(t *testing.T) {
	for name, c := range map[string]struct{ placed, want string }{
		"the daemon runs a release": {`{"package":"v0.20261225.1"}`, `package = "v0.20261225.1"`},
		"no release is placed":      {"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRent(t)
			if c.placed != "" {
				if err := os.WriteFile(filepath.Join(r.env.Release, ".fomo", "placed.json"), []byte(c.placed), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			r.pod.script = []string{"== all done"}
			r.pod.out["result.json"] = goodResult
			if _, err := r.rent(context.Background()); err != nil {
				t.Fatalf("%v\n%s", err, r.said())
			}
			host, script := -1, -1
			for i, cmd := range r.pod.srv.Commands() {
				switch {
				case strings.Contains(cmd.Line, "/etc/efiongs-fomo/host.toml"):
					host = i
					if got := strings.Contains(cmd.Stdin, `package = "v0.20261225.1"`); got != (c.want != "") || (c.want == "" && strings.Contains(cmd.Stdin, "package =")) {
						t.Errorf("the host file says %q, want the line %q", cmd.Stdin, c.want)
					}
				case script < 0 && (strings.Contains(cmd.Line, "/work/ci/") || strings.HasPrefix(cmd.Line, "mkdir -p /work/out;")):
					script = i
				}
			}
			if host < 0 || script < 0 || host > script {
				t.Errorf("the host file was written at command %d, the start script first touched the pod at %d", host, script)
			}
		})
	}
}

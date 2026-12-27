package sources

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/project"
)

const tailnetAnswer = `{"Peer": {"a": {"HostName": "acme-ci-1", "Online": false, "TailscaleIPs": ["100.64.0.9"]},
 "b": {"HostName": "acme-ci", "Online": true, "TailscaleIPs": ["100.64.0.5", "fd7a::5"]}, "c": {"HostName": "laptop", "Online": true, "TailscaleIPs": ["100.64.0.6"]}}}`

// boxFacts are what a box file says of the box: its daemon's notes.
var boxFacts = project.Box{Name: "acme-ci", ToolsFile: "/srv/ci/daemon/tools.json",
	Products: []project.Product{{Repository: "acme/app", Project: "acme", Note: "/srv/ci/landing.json"}}}

// toolsCall is the one command that reads tools.json.
var toolsCall = "cat /srv/ci/daemon/tools.json"

// fakeBox is the tailnet and the box's ssh in one: each ssh command is answered by its last words, and each call is kept with its time limit.
type fakeBox struct {
	mu      sync.Mutex
	calls   []string
	limits  []time.Duration
	answers map[string][2]string // a command's last word(s) -> {exit code, output}; "status --json" answers the tailnet
	before  func(*fakeBox)       // sets the answers a test changes between two reads, just before each ssh call
}

func (f *fakeBox) answer(line string, limit time.Duration) (int, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls, f.limits = append(f.calls, line), append(f.limits, limit)
	for suffix, a := range f.answers {
		if strings.HasSuffix(line, suffix) {
			code := 0
			if a[0] != "" {
				code = int(a[0][0] - '0')
			}
			return code, a[1]
		}
	}
	return 255, "no answer"
}

func (f *fakeBox) Status(context.Context) (tailnet.Status, error) {
	code, out := f.answer("status --json", time.Second)
	var s tailnet.Status
	if code != 0 {
		return s, &remote.Failure{Op: "tailscale status", Code: code}
	}
	return s, json.Unmarshal([]byte(out), &s)
}

func (f *fakeBox) Run(_ context.Context, ip, command string, _ []byte, limit time.Duration) (remote.Result, error) {
	if f.before != nil {
		f.before(f)
	}
	code, out := f.answer("ssh root@"+ip+" "+command, limit)
	return remote.Result{Code: code, Output: out}, nil
}

func (f *fakeBox) box() Box { return Box{Tailnet: f, SSH: f, Facts: boxFacts} }

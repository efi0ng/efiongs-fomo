package files_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/files"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
)

// server is fakeBox as the central Droplet a list is pushed to: what it answers about jobs and `ci-box computers`, and
// which of those verbs it was asked, in order.
type server struct {
	*fakeBox
	ready, note, pods, jobs, productJobs string
	heldJobs                             string // the job service's answer once held, when it differs
	verbs                                []string
	applyCode                            int
	applyErr                             error
	sent                                 string
}

func (s *server) Run(ctx context.Context, ip, command string, stdin []byte, limit time.Duration) (remote.Result, error) {
	switch {
	case strings.Contains(command, " computers "):
		verb := command[strings.LastIndex(command, " ")+1:]
		s.verbs = append(s.verbs, verb)
		switch verb {
		case "ready":
			return remote.Result{Output: s.ready}, nil
		case "apply":
			s.sent = string(stdin)
			return remote.Result{Code: s.applyCode, Output: "the landing daemon runs\n"}, s.applyErr
		}
		return remote.Result{Output: "done " + verb}, nil
	case strings.HasPrefix(command, ":"):
		return remote.Result{Output: s.note}, nil
	case strings.Contains(command, "pod-pool list"):
		return remote.Result{Output: s.pods}, nil
	case strings.Contains(command, "job-runner"):
		if ip == "100.64.0.8" {
			return remote.Result{Output: s.productJobs}, nil
		}
		if s.heldJobs != "" && len(s.verbs) > 0 && s.verbs[len(s.verbs)-1] == "hold" {
			return remote.Result{Output: s.heldJobs}, nil
		}
		return remote.Result{Output: s.jobs}, nil
	}
	return s.fakeBox.Run(ctx, ip, command, stdin, limit)
}

const (
	noJobs  = `{"ok":true,"jobs":[]}`
	runsJob = `{"ok":true,"jobs":[{"state":"running"}]}`
)

// Claim: a list that is missing, empty or from a checkout behind GitHub is refused, and so is a push while a job with a
// log folder runs anywhere or the server is too old, all before a write; whatever ends a push after the daemon was held
// releases it; a push that goes through sends the whole list and names who it removes.
func TestAPushOfTheComputersIsRefusedBeforeItWritesAndNeverLeavesTheDaemonHeld(t *testing.T) {
	var two computers.List
	for _, name := range []string{"one", "two"} {
		c, err := computers.MakeKeys(t.TempDir(), name)
		if err != nil {
			t.Fatal(err)
		}
		two = append(two, c)
	}
	onServer, _ := two.Text()
	one, _ := two[:1].Text()

	for name, c := range map[string]struct {
		local    string // computers.toml here; "-" is none
		behind   int
		lost     bool // the box file's write fails
		change   func(*server)
		refused  string // part of the line; "" is that the list was applied
		released bool
	}{
		"a computer removed":    {local: one},
		"a dev pod leased":      {local: one, change: func(s *server) { s.pods = `{"pods":[{"name":"d","kind":"dev","leased":{"plan":"p"}}]}` }},
		"no list here":          {local: "-", refused: "bring this checkout up to date"},
		"an empty list":         {local: "# nobody\n", refused: "bring this checkout up to date"},
		"behind GitHub":         {local: one, behind: 2, refused: "2 commits behind GitHub"},
		"an old server":         {local: one, change: func(s *server) { s.ready = "ci-box: unknown command" }, refused: "runs a release that cannot take"},
		"a job on the server":   {local: one, change: func(s *server) { s.jobs = runsJob }, refused: "a job runs on example-factory"},
		"a job on a product":    {local: one, change: func(s *server) { s.productJobs = runsJob }, refused: "a job runs on example-product"},
		"a landing":             {local: one, change: func(s *server) { s.note = "LANDING-NOTE-PRESENT\n" }, refused: "a landing is under way"},
		"a computer's review":   {local: one, change: func(s *server) { s.pods = `{"pods":[{"name":"r","leased":{"plan":"p"}}]}` }, refused: "the pod r runs a job"},
		"a silent pool":         {local: one, change: func(s *server) { s.pods = "timeout" }, refused: "cannot tell whether a job runs"},
		"a job just started":    {local: one, change: func(s *server) { s.heldJobs = runsJob }, refused: "a job runs", released: true},
		"the box file fails":    {local: one, lost: true, refused: "failed", released: true},
		"apply fails":           {local: one, change: func(s *server) { s.applyCode = 1 }, refused: "did not take the list", released: true},
		"the connection is cut": {local: one, change: func(s *server) { s.applyErr = errors.New("cut") }, refused: "did not take the list", released: true},
	} {
		r := newRig(t)
		r.cibox = boxtest.Central(t)
		r.box.files = map[string]string{cibox.BoxCopy: "old\n", cibox.ComputersCopy: onServer}
		if c.lost {
			r.box.failOn = map[string]int{cibox.BoxCopy: 1}
		}
		if c.local != "-" {
			if err := os.WriteFile(filepath.Join(r.cibox.Root, computers.FileName), []byte(c.local), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		s := &server{fakeBox: r.box, ready: files.Ready + "\n", pods: `{"pods":[{"name":"idle"}]}`, jobs: noJobs, productJobs: noJobs}
		if c.change != nil {
			c.change(s)
		}
		d := r.deps()
		d.SSH, d.Home = s, r.home
		d.Tailnet = twoBoxes{}
		d.Behind = func(context.Context) (int, error) { return c.behind, nil }
		writeKeys(t, r)
		err := files.PushBox(context.Background(), d, live)

		verbs := strings.Join(s.verbs, " ")
		held := strings.Contains(verbs, "hold")
		if c.refused == "" {
			if err != nil || verbs != "ready hold apply" || s.sent != one || !strings.Contains(r.said(), "removes the computer two") {
				t.Errorf("%s: %v, asked %q: %s", name, err, verbs, r.said())
			}
			continue
		}
		if err == nil || !strings.Contains(r.said(), c.refused) {
			t.Errorf("%s: %v: %s", name, err, r.said())
		}
		if released := strings.Contains(verbs, "release"); released != c.released {
			t.Errorf("%s: asked %q", name, verbs)
		}
		if !held && len(r.box.writes) != 0 {
			t.Errorf("%s: refused and yet wrote %v", name, r.box.writes)
		}
		if c.released && !strings.Contains(r.said(), "done release") {
			t.Errorf("%s: the release is not said: %s", name, r.said())
		}
	}
}

// twoBoxes is a tailnet where the product box has an address of its own.
type twoBoxes struct{}

func (twoBoxes) Status(ctx context.Context) (tailnet.Status, error) {
	st, err := onlineBox{[]string{live, product}}.Status(ctx)
	p := st.Peer[product]
	p.TailscaleIPs = []string{"100.64.0.8"}
	st.Peer[product] = p
	return st, err
}

// writeKeys puts the deploy key a live push sends below the rig's home.
func writeKeys(t *testing.T, r *rig) {
	t.Helper()
	key := filepath.Join(r.home, filepath.FromSlash(cibox.DefaultDeployKeyFile))
	if err := os.MkdirAll(filepath.Dir(key), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(key, []byte("sentinel-deploy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

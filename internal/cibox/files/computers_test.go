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

// server is fakeBox as the central Droplet a list is pushed to: what it answers as `ci-box computers`, what the product
// box says of its jobs, and which verbs it was asked, in order.
type server struct {
	*fakeBox
	ready, productJobs string
	verbs              []string
	applyCode          int
	applyErr           error
	sent, applied      string
}

func (s *server) Run(ctx context.Context, ip, command string, stdin []byte, limit time.Duration) (remote.Result, error) {
	switch {
	case strings.Contains(command, " computers "):
		if !strings.HasPrefix(command, "exec flock -n -E 75 "+cibox.PushLock+" ") {
			return remote.Result{}, errors.New("run without the push lock")
		}
		_, verb, _ := strings.Cut(command, "ci-box computers ")
		verb = strings.Trim(verb, `"'`)
		name, _, _ := strings.Cut(verb, " ")
		s.verbs = append(s.verbs, name)
		switch name {
		case "ready":
			return remote.Result{Output: s.ready}, nil
		case "apply":
			s.sent, s.applied = string(stdin), verb
			return remote.Result{Code: s.applyCode, Output: "the landing daemon runs\n"}, s.applyErr
		}
		return remote.Result{Output: "done " + name}, nil
	case strings.Contains(command, "job-runner"):
		return remote.Result{Output: s.productJobs}, nil
	}
	return s.fakeBox.Run(ctx, ip, command, stdin, limit)
}

const (
	noJobs  = `{"ok":true,"jobs":[]}`
	runsJob = `{"ok":true,"jobs":[{"state":"running"}]}`
)

// Claim: only the list on GitHub's default branch is sent, and a missing or empty one never; a push is refused before
// anything is written while the server cannot take it, another push runs or a product box's job does or may; a push the
// server did not take asks for the daemon's release; one that goes through sends the whole list, says who it removes
// and, when something later fails, that the list is in effect.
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
		github   string // on the default branch; "" is the same as here
		behind   int
		lost     bool // the box file's write fails
		twins    bool // two machines online are named like the product box
		change   func(*server)
		refused  string // part of the line; "" is that the list was applied
		released bool
	}{
		"a computer removed":    {local: one},
		"no list here":          {local: "-", refused: "bring this checkout up to date"},
		"an empty list":         {local: "# nobody\n", refused: "bring this checkout up to date"},
		"not committed":         {local: one, github: onServer, refused: "not the one on the default branch"},
		"behind GitHub":         {local: one, behind: 2, refused: "2 commits behind GitHub"},
		"an old server":         {local: one, change: func(s *server) { s.ready = "ci-box: unknown command" }, refused: "runs a release that cannot take"},
		"a job on a product":    {local: one, change: func(s *server) { s.productJobs = runsJob }, refused: "a job runs on example-product"},
		"two product boxes":     {local: one, twins: true, refused: "cannot tell which of"},
		"another push":          {local: one, change: func(s *server) { s.applyCode = cibox.PushBusy }, refused: "another push is under way"},
		"apply fails":           {local: one, change: func(s *server) { s.applyCode = 1 }, refused: "did not take the list", released: true},
		"the connection is cut": {local: one, change: func(s *server) { s.applyErr = errors.New("cut") }, refused: "whether the list is in effect is not known", released: true},
		"the box file fails":    {local: one, lost: true, refused: "IS in effect"},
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
		s := &server{fakeBox: r.box, ready: files.Ready + "\n", productJobs: noJobs}
		if c.change != nil {
			c.change(s)
		}
		d := r.deps()
		d.SSH, d.Home = s, r.home
		d.Tailnet = twoBoxes{c.twins}
		github := c.github
		if github == "" {
			github = c.local
		}
		d.Upstream = func(context.Context) (files.Upstream, error) {
			return files.Upstream{Behind: c.behind, List: github, Listed: true}, nil
		}
		writeKeys(t, r)
		err := files.PushBox(context.Background(), d, live)

		verbs := strings.Join(s.verbs, " ")
		if c.refused == "" {
			want := "apply " + cibox.Digest([]byte(onServer)) + " " + cibox.Digest([]byte(one))
			if err != nil || verbs != "ready apply" || s.sent != one || s.applied != want || !strings.Contains(r.said(), "removes the computer two") {
				t.Errorf("%s: %v, asked %q %q: %s", name, err, verbs, s.applied, r.said())
			}
			continue
		}
		if err == nil || !strings.Contains(r.said(), c.refused) {
			t.Errorf("%s: %v: %s", name, err, r.said())
		}
		if released := strings.Contains(verbs, "release"); released != c.released {
			t.Errorf("%s: asked %q", name, verbs)
		}
		if !c.lost && len(r.box.writes) != 0 {
			t.Errorf("%s: refused and yet wrote %v", name, r.box.writes)
		}
	}
}

// twoBoxes is a tailnet where the product box has an address of its own, and with twins an online namesake.
type twoBoxes struct{ twins bool }

func (b twoBoxes) Status(ctx context.Context) (tailnet.Status, error) {
	st, err := onlineBox{[]string{live, product}}.Status(ctx)
	p := st.Peer[product]
	p.TailscaleIPs = []string{"100.64.0.8"}
	st.Peer[product] = p
	if b.twins {
		st.Peer["twin"] = tailnet.Peer{HostName: product + "-1", Online: true, TailscaleIPs: []string{"100.64.0.9"}}
	}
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

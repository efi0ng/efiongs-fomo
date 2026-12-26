package landing

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// On a product box the job publishes the stages itself: the pod command hands its stages to the job and writes no file,
// the pod takes the release the request names and not the clone's, and the pod check's environment holds no login.
func TestAProductBoxsPodStagesReachTheJobAndItsPodCheckGetsNoLogin(t *testing.T) {
	r := newRent(t)
	// A product box's secrets file is in the job user's home, which also holds the product's clone: HOME stays.
	kept := WithoutLogins([]string{"HOME=/srv/factory", "A=/srv/factory/secrets.env", "B=/srv/factory/.config/ci/x"}, "/srv/factory/product", nil,
		"/srv/factory/secrets.env", "/srv/factory/.config/ci/jobs.json")
	if !slices.Equal(kept, []string{"HOME=/srv/factory"}) {
		t.Errorf("kept %q", kept)
	}
	t.Setenv("LANDING_CREDENTIALS", "/etc/pod-pool/agent.json")
	dump := filepath.Join(t.TempDir(), "check.env")
	r.env.Settings.PodCheck = []string{"sh", "-c", "env > " + dump}
	r.env.Environ = WithoutLogins(append(os.Environ(), "BROKER_LOGIN=/etc/pod-pool/jobs.json"), "", nil, "/etc/pod-pool/jobs.json")
	if err := os.WriteFile(filepath.Join(r.env.Release, ".fomo", "placed.json"), []byte(`{"package":"v0.0.1"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var stages []string
	release := "v0.20261226.4"
	r.rental.StageFile, r.rental.HostPackage = "", &release
	r.rental.Stage = func(stage string, _ int, _ bool) { mu.Lock(); stages = append(stages, stage); mu.Unlock() }
	r.pod.script = []string{"== merged into main", "tests/a.py::t PASSED [ 45%]", "== all done"}
	r.pod.out["result.json"] = goodResult
	if _, err := r.rent(context.Background()); err != nil {
		t.Fatalf("%v\n%s", err, r.said())
	}
	for _, want := range []string{StageRenting, StageWaiting("Card A"), StageSettingUp, StageTesting, StageFinishing} {
		if !slices.Contains(stages, want) {
			t.Errorf("no stage %q in %q", want, stages)
		}
	}
	if strings.Contains(r.said(), "@@stage") {
		t.Errorf("a stage's line was said:\n%s", r.said())
	}
	env, err := os.ReadFile(dump)
	if err != nil || !strings.Contains(string(env), "POD_NAME=") || strings.Contains(string(env), "LANDING_CREDENTIALS") || strings.Contains(string(env), "BROKER_LOGIN") {
		t.Errorf("the pod check's environment (%v):\n%s", err, env)
	}
	host := ""
	for _, cmd := range r.pod.srv.Commands() {
		if strings.Contains(cmd.Line, "/etc/efiongs-fomo/host.toml") {
			host = cmd.Stdin
		}
	}
	if !strings.Contains(host, `package = "v0.20261226.4"`) {
		t.Errorf("the pod's host file: %q", host)
	}
}

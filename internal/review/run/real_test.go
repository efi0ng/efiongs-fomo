package run_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/podssh"
	"github.com/efi0ng/efiongs-fomo/internal/podssh/sshtest"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/review/run"
)

// realRig is a rig whose pod is a real shell behind real SSH, git and tar (the pod's sshd and image stood in by a local
// bash), with a two-commit repository to review. The commands that run the harness, the report and the tests are the caller's.
func realRig(t *testing.T) (*rig, run.Deps) {
	t.Helper()
	for _, tool := range []string{"bash", "git", "tar", "timeout"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("this test needs %s on the PATH: %v", tool, err)
		}
	}
	bash, _ := exec.LookPath("bash")
	slash := func(path string) string { return filepath.ToSlash(path) }
	dir := t.TempDir()
	origin := filepath.Join(dir, "origin")
	git := func(args ...string) string {
		cmd := exec.Command("git", append([]string{"-C", origin, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if err := os.MkdirAll(origin, 0o755); err != nil {
		t.Fatal(err)
	}
	git("init", "-q", "--initial-branch=main")
	if err := os.WriteFile(filepath.Join(origin, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "-A")
	git("commit", "-q", "-m", "base")
	git("checkout", "-q", "-b", "work")
	if err := os.WriteFile(filepath.Join(origin, "b.txt"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "-A")
	git("commit", "-q", "-m", "work")

	private, public := sshtest.NewKey(t)
	server := sshtest.Start(t, public)
	server.Shell = bash
	client, err := podssh.NewClient(private)
	if err != nil {
		t.Fatal(err)
	}

	r := newRig(t)
	r.job.Branch, r.job.Head = "work", git("rev-parse", "HEAD")
	cfg := &r.job.Config
	cfg.WorkDir, cfg.BaseBranch, cfg.Git.RepoURL = slash(filepath.Join(dir, "work")), "main", slash(origin)
	cfg.Commands.Setup, cfg.Commands.Install, cfg.Commands.Check = "true", "true", "true"
	deps := r.deps()
	deps.PodHostFile = slash(filepath.Join(dir, "etc", "host.toml"))
	deps.Dial = func(pool.PodAccess) run.Pod {
		return podssh.Pod{Client: client, Target: podssh.Target{Address: server.Address, Port: server.Port, User: "root"}, HostKey: server.HostKey}
	}
	return r, deps
}

// A whole run over real SSH to a real shell, git and tar: the record comes back whole, so the tool's own harness.txt, the
// findings and the verdicts are in the result.
func TestARealShellRunBringsBackTheRecordWithItsOwnFilesFindingsAndVerdicts(t *testing.T) {
	r, deps := realRig(t)
	cfg := &r.job.Config
	cfg.Commands.Report = "echo harness-1.2.3; echo more"
	cfg.Commands.Test = `printf '=== short test summary info ===\nFAILED t::bug - x\n=== 1 failed, 1 passed in 1.00s ===\n'; exit 1`
	cfg.Commands.Run = `in=$(cat)
case "$in" in
*"Where to write the verdicts"*) echo '[{"test":"t::bug","verdict":"code_bug","evidence":"x.go:1"}]' > "$REVIEW_OUT/verdicts.json" ;;
*) echo '{"correctness":[{"id":"c1","title":"a bug","test":"t::bug","evidence":"e"}],"push_back":[{"point":"p","evidence":"e"}]}' > "$REVIEW_OUT/findings.json"
   mkdir -p "$REVIEW_CATCH_DIR"; echo 'def test_a(): pass' > "$REVIEW_CATCH_DIR/test_a.py" ;;
esac
echo '{"type":"message_end","message":{"role":"assistant","usage":{"input":10,"output":5,"cost":{"total":0.01}}}}'`
	if code := run.Run(context.Background(), deps, r.job); code != run.ExitRan {
		t.Fatalf("exit %d: %s", code, r.output())
	}
	res := r.result()
	if res.HarnessVersion != "harness-1.2.3" || res.Counts.Correctness != 1 || res.Counts.PushBack != 1 || len(res.Confirmed) != 1 || res.Triage.Status != "triaged" || res.RecordNote != "" {
		t.Fatalf("the record did not come back whole: version %q, counts %+v, confirmed %d, triage %+v, note %q\n%s", res.HarnessVersion, res.Counts, len(res.Confirmed), res.Triage, res.RecordNote, r.output())
	}
	// The pod's host file was really written by the command, whole and readable by every user (the install user is not root).
	// Windows reports 0666 for such a file, so the mode is checked elsewhere only.
	if info, err := os.Stat(deps.PodHostFile); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o644) {
		t.Errorf("the host file: %v, %v", info, err)
	} else if data, _ := os.ReadFile(deps.PodHostFile); !strings.Contains(string(data), "Factory host") || strings.Contains(string(data), "package =") {
		t.Errorf("the host file says %q", data)
	}
	for _, name := range []string{"harness.txt", "findings.json", "verdicts.json", "setup.out", "tests/test_a.py"} {
		if _, ok := r.pub.files[0][name]; !ok {
			t.Errorf("the published record lacks %s", name)
		}
	}
}

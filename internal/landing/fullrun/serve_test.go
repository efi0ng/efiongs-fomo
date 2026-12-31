package fullrun

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/passes"
)

// box is a product box's job service that runs nothing: a test ends its job.
type box struct {
	jobs   map[string]daemon.Job
	starts []boxjob.Scheduled
	refuse bool
}

func (b *box) Start(_ context.Context, id, kind string, args ...string) (daemon.Job, error) {
	asked, err := boxjob.ParseScheduled(args)
	if err != nil {
		return daemon.Job{}, err
	}
	if b.refuse {
		return daemon.Job{}, daemon.Refused{Reason: "not now"}
	}
	b.starts = append(b.starts, asked)
	b.jobs[id] = daemon.Job{ID: id, Kind: kind, State: "running"}
	return b.jobs[id], nil
}

func (b *box) Get(_ context.Context, id string) (daemon.Job, error) {
	if job, ok := b.jobs[id]; ok {
		return job, nil
	}
	return daemon.Job{}, daemon.Unknown{Reason: "no record"}
}

func (b *box) Running(context.Context) ([]daemon.Job, error) { return nil, nil }
func (b *box) Heard(string) (*boxjob.Stage, *boxjob.End)     { return nil, nil }

type store map[string]string

func (s store) Get(_ context.Context, key string) (string, bool, error) {
	text, ok := s[key]
	return text, ok, nil
}

func (s store) Put(_ context.Context, key, text string) error {
	s[key] = text
	return nil
}

// pusher pushes as the daemon's client does, leases and all. before runs first, as someone else's push would. It refuses
// a call with no time limit.
type pusher struct{ before func() }

func (p *pusher) PushRefs(ctx context.Context, checkout string, _ bool, refs ...githubapp.RefPush) (string, error) {
	if _, limited := ctx.Deadline(); !limited {
		return "", errors.New("a push with no time limit")
	}
	if p.before != nil {
		p.before()
		p.before = nil
	}
	args := []string{"-C", checkout, "push", "-q", "--force-with-lease=" + refs[0].Dst + ":" + refs[0].Lease, "origin", refs[0].Src + ":" + refs[0].Dst}
	out, err := exec.CommandContext(ctx, "git", args...).CombinedOutput()
	return string(out), err
}

// A request for an older commit starts one job for it, which a restarted daemon takes up and does not start again; its
// record is then a pass a release finds, also when the box no longer knows the job, and the request goes. Asked again, it
// starts no run. A commit off the target is refused by name.
func TestARequestedFullRunIsServedOnceAndItsPassIsFound(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"app.txt": "a\n"}, nil)
	git := func(args ...string) string { return gitfixture.Git(t, p.Main, args...) }
	old := git("rev-parse", "HEAD")
	gitfixture.Write(t, p.Main, "app.txt", "b\n")
	git("commit", "-q", "-am", "newer")
	git("push", "-q", "origin", "main")
	work := filepath.Join(p.Root, "work")
	gitfixture.Git(t, p.Root, "clone", "-q", p.Origin, work)
	git("tag", "-a", "-m", "please", RequestTag, old) // an annotated tag, as tag.gpgSign makes one
	git("push", "-q", "origin", "refs/tags/"+RequestTag)

	kept, jobs := store{}, &box{jobs: map[string]daemon.Job{}}
	s := Server{Passes: passes.Log{Git: landing.ExecGit, Work: work, Target: "main", Store: kept, Ensure: func(context.Context, string) error { return nil }},
		Push: &pusher{}, Dir: t.TempDir(), Box: jobs, Kind: "full-suite-b", Release: func() string { return "v1" }, Records: kept,
		LogPrefix: ".", Now: func() time.Time { return time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC) }}
	serve := func(free bool) string {
		line, err := s.Serve(context.Background(), free)
		if err != nil {
			t.Fatal(err)
		}
		return line
	}
	if serve(false) != "" || len(jobs.starts) != 0 {
		t.Fatal("a run started while a test waited for its turn")
	}
	serve(true)
	serve(true) // a restart holds nothing but the state file
	if len(jobs.starts) != 1 || jobs.starts[0].Head != old || jobs.starts[0].Release != "v1" {
		t.Fatalf("starts %+v", jobs.starts)
	}
	id, code := jobs.starts[0].Job, 0
	jobs.jobs[id] = daemon.Job{ID: id, State: "ended", ExitCode: &code}
	kept[boxjob.AnswerKey(id)] = answerOf(id, old, git("rev-parse", old+"^{tree}"))
	delete(jobs.jobs, id) // the box forgot the job: its stored answer is still this run's
	if line := serve(false); line != "full run request: a full pass is on record for "+old+"." {
		t.Fatalf("%q", line)
	}
	if found, err := s.Passes.Find(context.Background(), old); !found || err != nil || kept["scheduled/r1/job.json"] == "" {
		t.Fatalf("found %v %v, kept %v", found, err, kept)
	}
	if tags := gitfixture.Git(t, p.Origin, "tag", "-l"); tags != "" || serve(true) != "" || len(jobs.starts) != 1 {
		t.Fatalf("served twice: tags %q, starts %d", tags, len(jobs.starts))
	}
	if ok, words := Request(context.Background(), landing.ExecGit, work, "main", old, ""); !ok || !strings.Contains(words, old) {
		t.Fatal(words)
	}
	if line := serve(true); line != "full run request: a full pass is already on record for "+old+", so nothing was run." || len(jobs.starts) != 1 {
		t.Fatalf("a pass on record: %q, starts %d", line, len(jobs.starts))
	}

	git("checkout", "-q", "-b", "side")
	gitfixture.Write(t, p.Main, "app.txt", "side\n")
	git("commit", "-q", "-am", "side")
	side := git("rev-parse", "HEAD")
	git("push", "-q", "origin", "side:refs/tags/"+RequestTag)
	if line := serve(true); line != "full run request: the commit "+side+" is not on main, so nothing was run." || len(jobs.starts) != 1 {
		t.Fatalf("%q", line)
	}
}

func answerOf(job, commit, tree string) string {
	return `{"job":"` + job + `","result":{"outcome":"verified","exit_status":0,"run_id":"r1","scope":"full","result_read":true,"flaky_accepted":[],` +
		`"branch_head":"` + commit + `","tree":"` + tree + `"}}`
}

// A request stays when git cannot tell where its commit is. One withdrawn or moved before a start is dropped unrun, and a
// tag moved as a run is finished stays. A run is a pass only when its own job ended well and wrote the answer.
func TestAFullRunTrustsOnlyItsStandingRequestAndItsOwnGoodEnd(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"app.txt": "a\n"}, nil)
	git := func(args ...string) string { return gitfixture.Git(t, p.Main, args...) }
	old := git("rev-parse", "HEAD")
	gitfixture.Write(t, p.Main, "app.txt", "b\n")
	git("commit", "-q", "-am", "newer")
	git("push", "-q", "origin", "main")
	newer := git("rev-parse", "HEAD")
	work := filepath.Join(p.Root, "work")
	gitfixture.Git(t, p.Root, "clone", "-q", p.Origin, work)
	ask := func(commit string) { git("push", "-q", "-f", "origin", commit+":refs/tags/"+RequestTag) }
	asked := func() string { return gitfixture.Git(t, p.Origin, "tag", "-l", "--format=%(objectname)", RequestTag) }

	broken := true
	cannotTell := func(ctx context.Context, dir string, args ...string) (int, string) {
		if broken && args[0] == "merge-base" {
			return 128, "bad object"
		}
		return landing.ExecGit(ctx, dir, args...)
	}
	kept, jobs, push := store{}, &box{jobs: map[string]daemon.Job{}}, &pusher{}
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	s := Server{Passes: passes.Log{Git: cannotTell, Work: work, Target: "main", Store: kept, Ensure: func(context.Context, string) error { return nil }},
		Push: push, Dir: t.TempDir(), Box: jobs, Kind: "full-suite-b", Release: func() string { return "v1" }, Records: kept,
		LogPrefix: ".", Now: func() time.Time { return now }}
	serve := func() string {
		line, err := s.Serve(context.Background(), true)
		if err != nil {
			t.Fatal(err)
		}
		return line
	}
	ask(old)
	if _, err := s.Serve(context.Background(), true); err == nil || asked() != old || len(jobs.starts) != 0 {
		t.Fatalf("git that cannot tell: %v, asked %q", err, asked())
	}
	broken = false

	jobs.refuse = true
	serve()
	ask(newer)
	jobs.refuse, now = false, now.Add(5*time.Minute)
	if line := serve(); !strings.Contains(line, "no longer asks for "+old) || len(jobs.starts) != 0 || asked() != newer {
		t.Fatalf("a moved request: %q, starts %+v", line, jobs.starts)
	}

	// Its job fails, though an answer that would pass is there.
	serve()
	id, code := jobs.starts[0].Job, landing.ExitStopped
	jobs.jobs[id] = daemon.Job{ID: id, State: "ended", ExitCode: &code}
	kept[boxjob.AnswerKey(id)] = answerOf(id, newer, git("rev-parse", newer+"^{tree}"))
	if line := serve(); !strings.Contains(line, "did not end well") || asked() != "" {
		t.Fatalf("a failed job: %q", line)
	}

	// Its job ends well with another job's answer, and the request is moved as it is finished.
	ask(newer)
	now = now.Add(time.Minute)
	serve()
	id, code = jobs.starts[1].Job, 0
	jobs.jobs[id] = daemon.Job{ID: id, State: "ended", ExitCode: &code}
	kept[boxjob.AnswerKey(id)] = answerOf(jobs.starts[0].Job, newer, git("rev-parse", newer+"^{tree}"))
	push.before = func() { ask(old) }
	if _, err := s.Serve(context.Background(), false); err == nil || asked() != old {
		t.Fatalf("a tag moved as the run was finished: %v, asked %q", err, asked())
	}
	if line := serve(); !strings.Contains(line, "of another job") || asked() != old {
		t.Fatalf("another job's answer: %q", line)
	}
	if found, err := s.Passes.Find(context.Background(), newer); found || err != nil {
		t.Fatalf("a pass from no good run: %v %v", found, err)
	}
}

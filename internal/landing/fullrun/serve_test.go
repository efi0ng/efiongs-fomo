package fullrun

import (
	"context"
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
}

func (b *box) Start(_ context.Context, id, kind string, args ...string) (daemon.Job, error) {
	asked, err := boxjob.ParseScheduled(args)
	if err != nil {
		return daemon.Job{}, err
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

type pusher struct{}

func (pusher) PushRefs(ctx context.Context, checkout string, _ bool, refs ...githubapp.RefPush) (string, error) {
	out, err := exec.CommandContext(ctx, "git", "-C", checkout, "push", "-q", "origin", refs[0].Src+":"+refs[0].Dst).CombinedOutput()
	return string(out), err
}

// A request for an older commit starts one job for it, which a restarted daemon takes up and does not start again; its
// record is then a pass a release finds, and the request goes. A commit off the target is refused by name.
func TestARequestedFullRunIsServedOnceAndItsPassIsFound(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"app.txt": "a\n"}, nil)
	git := func(args ...string) string { return gitfixture.Git(t, p.Main, args...) }
	old := git("rev-parse", "HEAD")
	gitfixture.Write(t, p.Main, "app.txt", "b\n")
	git("commit", "-q", "-am", "newer")
	git("push", "-q", "origin", "main")
	work := filepath.Join(p.Root, "work")
	gitfixture.Git(t, p.Root, "clone", "-q", p.Origin, work)
	ok, words := Request(context.Background(), landing.ExecGit, work, "main", old, "")
	if !ok || !strings.Contains(words, old) {
		t.Fatal(words)
	}

	kept, jobs := store{}, &box{jobs: map[string]daemon.Job{}}
	s := Server{Passes: passes.Log{Git: landing.ExecGit, Work: work, Target: "main", Store: kept, Ensure: func(context.Context, string) error { return nil }},
		Push: pusher{}, Dir: t.TempDir(), Box: jobs, Kind: "full-suite-b", Release: func() string { return "v1" }, Records: kept,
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
	kept[boxjob.AnswerKey(id)] = `{"result":{"outcome":"verified","exit_status":0,"run_id":"r1","scope":"full","result_read":true,"flaky_accepted":[],` +
		`"branch_head":"` + old + `","tree":"` + git("rev-parse", old+"^{tree}") + `"}}`
	if line := serve(false); line != "full run request: a full pass is on record for "+old+"." {
		t.Fatalf("%q", line)
	}
	if found, err := s.Passes.Find(context.Background(), old); !found || err != nil || kept["scheduled/r1/job.json"] == "" {
		t.Fatalf("found %v %v, kept %v", found, err, kept)
	}
	if tags := gitfixture.Git(t, p.Origin, "tag", "-l"); tags != "" || serve(true) != "" || len(jobs.starts) != 1 {
		t.Fatalf("served twice: tags %q, starts %d", tags, len(jobs.starts))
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

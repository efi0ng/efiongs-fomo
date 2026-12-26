package daemon

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/brokerconf"
	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/landingstage"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/pool/client"
	"github.com/efi0ng/efiongs-fomo/internal/pool/pooltest"
)

const productBoxName = "example-product"

// fakeBox is a product box's job service on the real broker, with the box's own login: it runs nothing, and a test says
// what its jobs report and how they end.
type fakeBox struct {
	t    *testing.T
	nc   *nats.Conn
	subs []*nats.Subscription

	mu     sync.Mutex
	jobs   map[string]jobs.Job
	starts []jobs.StartIn
	garble bool   // the next start runs, and its answer cannot be read
	refuse string // the next start is refused with this
}

func (b *fakeBox) serve() {
	b.t.Helper()
	answer := func(subject string, f func(data []byte) (jobs.Reply, bool)) {
		sub, err := b.nc.Subscribe(jobs.SubjectOn(productBoxName, subject), func(msg *nats.Msg) {
			b.mu.Lock()
			defer b.mu.Unlock()
			reply, readable := f(msg.Data)
			data, _ := json.Marshal(reply)
			if !readable {
				data = []byte("cut off")
			}
			_ = msg.Respond(data)
		})
		if err != nil {
			b.t.Fatal(err)
		}
		b.subs = append(b.subs, sub)
	}
	answer(jobs.SubjectStart, func(data []byte) (jobs.Reply, bool) {
		var in jobs.StartIn
		_ = json.Unmarshal(data, &in)
		if why := b.refuse; why != "" {
			b.refuse = ""
			return jobs.Reply{Error: why}, true
		}
		job, known := b.jobs[in.ID]
		if !known {
			job = jobs.Job{ID: in.ID, Kind: in.Kind, Args: in.Args, State: jobs.StateRunning}
			b.jobs[in.ID], b.starts = job, append(b.starts, in)
		}
		readable := !b.garble
		b.garble = false
		return jobs.Reply{OK: true, Job: &job}, readable
	})
	answer(jobs.SubjectGet, func(data []byte) (jobs.Reply, bool) {
		var in jobs.GetIn
		_ = json.Unmarshal(data, &in)
		job, known := b.jobs[in.ID]
		if !known {
			return jobs.Reply{Unknown: true, Error: "no record of " + in.ID}, true
		}
		return jobs.Reply{OK: true, Job: &job}, true
	})
	answer(jobs.SubjectList, func([]byte) (jobs.Reply, bool) {
		reply := jobs.Reply{OK: true}
		for _, job := range b.jobs {
			reply.Jobs = append(reply.Jobs, job)
		}
		return reply, true
	})
	if err := b.nc.Flush(); err != nil {
		b.t.Fatal(err)
	}
}

func (b *fakeBox) down() {
	for _, sub := range b.subs {
		_ = sub.Unsubscribe()
	}
	b.subs = nil
	_ = b.nc.Flush()
}

func (b *fakeBox) publish(subject string, message any) {
	b.t.Helper()
	data, _ := json.Marshal(message)
	if err := b.nc.Publish(subject, data); err != nil || b.nc.Flush() != nil {
		b.t.Fatal("not published: ", err)
	}
}

// end ends the job, after the end message when the job sent one.
func (b *fakeBox) end(id string, code int, said *boxjob.End) {
	b.t.Helper()
	if said != nil {
		said.V, said.Job = boxjob.Version, id
		b.publish(jobs.EndSubject(productBoxName, id), said)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	job := b.jobs[id]
	job.State, job.ExitCode = jobs.StateEnded, &code
	b.jobs[id] = job
}

func (b *fakeBox) started() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	ids := []string{}
	for _, in := range b.starts {
		ids = append(ids, in.ID)
	}
	return ids
}

func (b *fakeBox) request(i int) boxjob.Request {
	b.t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	req, err := boxjob.ParseArgs(b.starts[i].Args)
	if err != nil || b.starts[i].Kind != jobKind {
		b.t.Fatalf("start %+v: %v", b.starts[i], err)
	}
	return req
}

// boxStore is the log store as far as the daemon reads and writes it for a product box.
type boxStore map[string]string

func (f boxStore) Get(_ context.Context, key string) (string, bool, error) {
	text, ok := f[key]
	return text, ok, nil
}

func (f boxStore) Put(_ context.Context, key, text string) error {
	f[key] = text
	return nil
}

// boxRig is a rig whose project's test runs on a product box, on a broker of the config a product box gets.
type boxRig struct {
	*rig
	box     *fakeBox
	records boxStore
	jobs    *BoxJobs
	now     time.Time
}

func newBoxRig(t *testing.T) *boxRig {
	t.Helper()
	dir := t.TempDir()
	broker := filepath.Join(dir, "broker")
	if err := brokerconf.Write(broker, pool.Broker{Listen: "127.0.0.1:-1", StoreDir: filepath.Join(dir, "js")}, nil, productBoxName); err != nil {
		t.Fatal(err)
	}
	server := pooltest.Server(t, filepath.Join(broker, brokerconf.ConfigFile))
	login, err := brokerconf.LoadCredentials(filepath.Join(broker, brokerconf.BoxDir, productBoxName, brokerconf.JobsCred))
	if err != nil {
		t.Fatal(err)
	}
	b := &boxRig{rig: newRig(t), records: boxStore{}, now: t0}
	b.box = &fakeBox{t: t, nc: pooltest.Connect(t, server, nats.UserInfo(login.User, login.Password)), jobs: map[string]jobs.Job{}}
	b.box.serve()
	b.jobs = &BoxJobs{Box: productBoxName, Dial: func() (*nats.Conn, error) {
		return client.Connect(server.ClientURL(), filepath.Join(broker, brokerconf.CallerCred), "daemon")
	}}
	t.Cleanup(b.jobs.Close)
	b.settings = landing.Settings{} // the daemon has no deploy key of its own to verify for a box's test
	b.restart()
	return b
}

func (b *boxRig) restart() {
	p := Project{Repo: repo, Dir: b.dir, Kind: jobKind, Facts: facts(), Interval: time.Second, Box: &ProductBox{
		Jobs: b.jobs, Records: b.records, LogPrefix: "widgets", Release: func() string { return "v0.20261226.4" },
		Commits: func(context.Context, int) ([]githubapp.Commit, error) {
			return []githubapp.Commit{{SHA: head7, Parents: []string{sha('9'), sha('b')}}}, nil
		},
	}}
	l := New(p, b.gh, b.gh, nil)
	l.Now = func() time.Time { return b.now }
	l.Say = func(s string) { b.said = append(b.said, s) }
	l.Stopping = func() bool { return b.stop }
	l.Sleep = func(context.Context, time.Duration) {}
	b.loop = l
}

func (b *boxRig) begin() boxjob.Request {
	b.t.Helper()
	b.readyToTest()
	b.mustPass()
	if got := b.box.started(); !slices.Equal(got, []string{job7}) {
		b.t.Fatalf("started %v\n%v", got, b.said)
	}
	return b.box.request(0)
}

func document(t *testing.T, doc map[string]any) []byte {
	t.Helper()
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// posted is what GitHub holds of the pull request's head: every field of its statuses and its comments.
func (r *rig) posted() ([]githubapp.Status, []githubapp.Comment) {
	return r.gh.statuses[head7], r.gh.comments[7]
}

// A test on a product box ends with the status and the comment a job beside the daemon gives for the same result, byte
// for byte, however the result comes back; its stage words reach the note in the format the Monitor reads.
func TestAProductBoxsTestPostsWhatALocalJobsDoes(t *testing.T) {
	stopped := landing.NewDocument("plan-7", "wip/plan-7", "main", false, false, false, "2026-12-19T10:00:00Z")
	stopped.Finish("stopped", "no card today")
	for name, c := range map[string]struct {
		ran                   bool // the run got a run id
		sent, stored, endLost bool // the result rides on the end; the record is in the log store; no end is heard
	}{
		"a finished run":            {ran: true, stored: true},
		"a run that never started":  {sent: true, stored: true},
		"a record that was lost":    {ran: true, sent: true},
		"an end the daemon missed":  {ran: true, stored: true, endLost: true},
		"neither a record nor word": {ran: true, endLost: true},
	} {
		t.Run(name, func(t *testing.T) {
			b := newBoxRig(t)
			b.gh.statuses[sha('9')] = []githubapp.Status{{Context: landing.StatusContext, Creator: bot, State: "success", Description: landing.PassedText(sha('8'))}}
			req := b.begin()
			if req.Release != "v0.20261226.4" || req.Parent != sha('9') || req.ParentPassed != sha('8') || req.Base != sha('b') {
				t.Errorf("request %+v", req)
			}

			percent := 45
			b.box.publish(jobs.StageSubject(productBoxName, job7), boxjob.Stage{V: boxjob.Version, Job: job7, Stage: landing.StageTesting, Started: "2026-12-19T10:00:00.000000+00:00", Percent: &percent})
			b.mustPass()
			note := mustRead(t, b.loop.requestPath())
			local := filepath.Join(t.TempDir(), "landing.json")
			other := newRig(t)
			other.start()
			write(t, local, mustRead(t, other.loop.requestPath()))
			landing.NewStageWriter(local, func() time.Time { return t0 })(landing.StageTesting, percent, false)
			if note != mustRead(t, local) {
				t.Errorf("the note:\n%s\nbeside the daemon:\n%s", note, mustRead(t, local))
			}
			record, err := landingstage.Decode([]byte(note))
			if words := landingstage.StepWords(record, t0.Add(time.Minute)); err != nil || words != "running the tests, 45% · 1 min" {
				t.Errorf("the Monitor reads %q: %v", words, err)
			}

			doc, code := stopped.Indented(), stopped.ExitStatus
			if c.ran {
				result := counted(head7, sha('b'))
				result["run_id"] = req.RunID()
				doc, code = document(t, result), 0
			}
			end := &boxjob.End{RunID: req.RunID()}
			if c.sent {
				end.Result = doc
			}
			if c.stored {
				b.records[boxjob.RecordKey(req.RunID())] = string(doc)
			}
			if c.endLost {
				end = nil
				b.restart()
			}
			b.box.end(job7, code, end)
			b.mustPass()

			lost := !c.sent && !c.stored
			other.jobs.end(job7, code)
			if !lost {
				write(t, filepath.Join(other.dir, job7+".json"), string(doc))
			}
			other.mustPass()
			statuses, comments := b.posted()
			wantStatuses, wantComments := other.posted()
			if !reflect.DeepEqual(statuses, wantStatuses) || !reflect.DeepEqual(comments, wantComments) || len(comments) != 1 {
				t.Errorf("posted\n%+v\n%+v\nbeside the daemon\n%+v\n%+v\n%v", statuses, comments, wantStatuses, wantComments, b.said)
			}
			if b.exists("landing.json") {
				t.Error("the slot is still held")
			}
			copied := b.records[landing.RecordKey("widgets", req.RunID(), false)]
			if want := c.ran && !lost; (copied != "") != want {
				t.Errorf("copied for the history: %q, want %v", copied, want)
			}
		})
	}
}

// A box that cannot run the test yet is waited for: the pending status stays, so no try is used and nothing is posted,
// and it is asked again later under a new job id. A start with no answer and a restart start no second job. A stop and
// the update do not wait for the box, and the idle check sees its job.
func TestAWaitForAProductBoxUsesNoTryAndARestartStartsNoSecondJob(t *testing.T) {
	b := newBoxRig(t)
	ctx := context.Background()
	b.box.garble = true
	b.begin()
	sup := &Supervisor{Host: Host{Projects: []Entry{{Repo: repo, JobKind: jobKind, Box: productBoxName}}}, Boxes: map[string]JobService{productBoxName: b.jobs}}
	every := EveryJobs{Here: newJobs(), Boxes: map[string]*BoxJobs{productBoxName: b.jobs}}
	b.restart()
	b.now = b.now.Add(time.Hour)
	b.mustPass()
	if got := b.box.started(); len(got) != 1 || b.loop.waiting() {
		t.Fatalf("after no answer and a restart: started %v, waiting %v\n%v", got, b.loop.waiting(), b.said)
	}
	idle, err := sup.Idle(ctx)
	if running, _ := every.Running(ctx); err != nil || idle || len(running) != 1 {
		t.Errorf("a job runs on the box: idle %v %v, the update sees %v", idle, err, running)
	}

	updates := 0
	b.loop.Hooks.Update = func(context.Context, bool) (bool, error) { updates++; return false, nil }
	waits := func(when, words string, starts int) {
		t.Helper()
		b.mustPass()
		b.mustPass() // no second ask before its time
		note, ok := b.loop.note()
		if !ok || note.RetryAt == "" || note.Stage != waitingWords+words || len(b.box.started()) != starts {
			t.Fatalf("%s: note %+v, started %v\n%v", when, note, b.box.started(), b.said)
		}
		if _, comments := b.posted(); len(comments) != 0 || !slices.Equal(b.gh.of(head7), []string{"pending: Testing on bbbbbbbb (try 1)"}) {
			t.Fatalf("%s: posted %v %v", when, b.gh.of(head7), comments)
		}
		b.stop = true
		b.loop.Run(ctx, false) // returns: a stop waits for no box
		b.stop = false
		b.now = b.now.Add(lastWait)
	}
	b.box.end(job7, boxjob.ExitWait, &boxjob.End{Wait: boxjob.OtherRelease})
	waits("another release", "it runs another Factory release", 1)
	if updates == 0 {
		t.Error("the daemon's update was not asked while the test waited")
	}
	b.box.refuse = `the kind "pr-test-widgets" ` + jobs.ArgumentNotAllowed + ` "--request-x=1"`
	waits("a refused argument", "it runs an older Factory release", 1)
	b.mustPass()           // asked again, under a new id
	second := job7 + "-w3" // -w2 was refused, so the box holds no record of it
	if got := b.box.started(); !slices.Equal(got, []string{job7, second}) {
		t.Fatalf("started %v\n%v", got, b.said)
	}
	b.box.end(second, boxjob.ExitWait, nil)
	waits("its clone held, the end missed", "it could not run the job yet", 2)

	b.gh.open[0].Base.Ref = "maintenance" // retargeted while it waited: its test was asked for against the old target
	b.mustPass()
	if got := b.box.started(); len(got) != 2 || b.exists("landing.json") {
		t.Fatalf("a retargeted pull request was tested again: started %v\n%v", got, b.said)
	}

	b.box.down()
	b.mustPass()
	if got := b.box.started(); len(got) != 2 || len(b.gh.of(head7)) != 1 {
		t.Fatalf("a box that is down: started %v, statuses %v", got, b.gh.of(head7))
	}
	if running, err := every.Running(ctx); err != nil || len(running) != 0 {
		t.Errorf("a box that is down holds the update back: %v %v", running, err)
	}
	if _, err := sup.Idle(ctx); err == nil {
		t.Error("a box that is down was called idle")
	}

	// A pull request not yet tested, with the box down: nothing is posted and no pass fails.
	b.gh.open = []githubapp.Pull{approved(8, sha('d'))}
	if err := b.loop.clear(landing.Request{}); err != nil {
		t.Fatal(err)
	}
	b.mustPass()
	b.mustPass()
	if len(b.gh.of(sha('d'))) != 0 || b.exists("landing.json") || strings.Count(strings.Join(b.said, "\n"), "nothing is started until it does") != 1 {
		t.Errorf("a box that is down: %v\n%v", b.gh.of(sha('d')), b.said)
	}
}

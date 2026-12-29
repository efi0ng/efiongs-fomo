package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
)

// BoxJobs is a product box's job service as the daemon reaches it: over the broker, on the box's subjects, with the
// daemon's job caller login. The same connection hears the box's stage words and ends from before its first call, so an
// end a job sent is here before the service says the job ended. What it hears is a product box's word: untrusted data.
type BoxJobs struct {
	Box string
	// Dial connects to the broker; it is called on the first use and again after a connection that closed for good.
	Dial func() (*nats.Conn, error)

	mu    sync.Mutex
	nc    *nats.Conn
	said  chan *nats.Msg
	heard map[string]*heard // by job id: a test and a scheduled job may run there at once
	order []string          // the ids of heard, oldest first
}

// heard is what one job said and was not yet read.
type heard struct {
	stage *boxjob.Stage
	end   *boxjob.End
}

var _ JobService = (*BoxJobs)(nil)

// boxSaid is how many of a box's messages wait to be read: more than a run has between two readings. heardJobs is how
// many jobs' words are kept, more than a box runs at once; the job's record and the log store hold what is dropped.
const (
	boxSaid   = 256
	heardJobs = 16
)

// conn is the connection, subscribed to the box's stages and ends. The caller holds mu.
func (b *BoxJobs) conn() (*nats.Conn, error) {
	if b.nc != nil && !b.nc.IsClosed() {
		return b.nc, nil
	}
	nc, err := b.Dial()
	if err != nil {
		return nil, err
	}
	said := make(chan *nats.Msg, boxSaid)
	for _, subject := range jobs.EventSubjects(b.Box) {
		if _, err := nc.ChanSubscribe(subject, said); err != nil {
			nc.Close()
			return nil, err
		}
	}
	if err := nc.FlushTimeout(callTimeout * time.Second); err != nil {
		nc.Close()
		return nil, err
	}
	b.nc, b.said = nc, said
	return nc, nil
}

// Heard is what the box has said of the job: its newest stage since the last call, and its end once it was heard.
func (b *BoxJobs) Heard(id string) (stage *boxjob.Stage, end *boxjob.End) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for len(b.said) > 0 {
		msg := <-b.said
		if job, ok := strings.CutPrefix(msg.Subject, jobs.StageSubject(b.Box, "")); ok {
			if s, err := boxjob.DecodeStage(msg.Data, job); err == nil {
				b.of(job).stage = &s
			}
		} else if job, ok := strings.CutPrefix(msg.Subject, jobs.EndSubject(b.Box, "")); ok {
			if e, err := boxjob.DecodeEnd(msg.Data, job); err == nil {
				b.of(job).end = &e
			}
		}
	}
	h := b.heard[id]
	if h == nil {
		return nil, nil
	}
	stage, h.stage = h.stage, nil
	return stage, h.end
}

// of is what is kept of the job's words. The caller holds mu.
func (b *BoxJobs) of(job string) *heard {
	if h := b.heard[job]; h != nil {
		return h
	}
	if b.heard == nil {
		b.heard = map[string]*heard{}
	}
	if len(b.order) == heardJobs {
		delete(b.heard, b.order[0])
		b.order = b.order[1:]
	}
	h := &heard{}
	b.heard[job], b.order = h, append(b.order, job)
	return h
}

// Close ends the connection.
func (b *BoxJobs) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.nc != nil {
		b.nc.Close()
	}
}

// AskUpdate asks the box to start its own self-update. Each ask is a new job, since the service starts nothing for an id
// it knows.
func (b *BoxJobs) AskUpdate(ctx context.Context, now time.Time) error {
	_, err := b.Start(ctx, "box-update-"+strconv.FormatInt(now.Unix(), 10), boxjob.UpdateKind(b.Box))
	return err
}

// ask is the service's reply on the subject; a box that cannot be asked, or does not answer, is NoAnswer.
func (b *BoxJobs) ask(ctx context.Context, subject string, request any) (jobs.Reply, error) {
	silent := func(err error) (jobs.Reply, error) {
		return jobs.Reply{}, NoAnswer{fmt.Sprintf("the job service of %s did not answer: %v", b.Box, err)}
	}
	b.mu.Lock()
	nc, err := b.conn()
	b.mu.Unlock()
	if err != nil {
		return silent(err)
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout*time.Second)
	defer cancel()
	data, err := json.Marshal(request)
	if err != nil {
		return silent(err)
	}
	msg, err := nc.RequestWithContext(ctx, jobs.SubjectOn(b.Box, subject), data)
	if err != nil {
		return silent(err)
	}
	var reply jobs.Reply
	if err := json.Unmarshal(msg.Data, &reply); err != nil {
		return silent(err)
	}
	return reply, nil
}

func (b *BoxJobs) one(ctx context.Context, verb, subject string, request any) (Job, error) {
	reply, err := b.ask(ctx, subject, request)
	if err != nil {
		return Job{}, err
	}
	return replyJob(verb, reply)
}

func (b *BoxJobs) Start(ctx context.Context, id, kind string, args ...string) (Job, error) {
	return b.one(ctx, "start", jobs.SubjectStart, jobs.StartIn{V: jobs.ProtocolVersion, ID: id, Kind: kind, Args: args})
}

func (b *BoxJobs) Get(ctx context.Context, id string) (Job, error) {
	return b.one(ctx, "get", jobs.SubjectGet, jobs.GetIn{V: jobs.ProtocolVersion, ID: id})
}

func (b *BoxJobs) Running(ctx context.Context) ([]Job, error) {
	reply, err := b.ask(ctx, jobs.SubjectList, jobs.ListIn{V: jobs.ProtocolVersion})
	if err != nil {
		return nil, err
	}
	return runningOf(reply)
}

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/jobtoken"
)

const (
	reportEvery = 60 * time.Second
	// A cycle may wait this long for the lock and the read, and for each message to be taken.
	cycleReadLimit = 120 * time.Second
	cycleSendLimit = 20 * time.Second
	// exitWithin is all the time the last pair takes after the input closes.
	exitWithin = 60 * time.Second
)

// reportCommand sends the account's model use to the broker every minute, as two messages (the state, kind `account`, and
// the usage, kind `usage`), until its input closes: it then sends one last pair, idle and final, and returns.
func reportCommand(args []string, in io.Reader, errs io.Writer, now func() time.Time) error {
	flags := flag.NewFlagSet("report", flag.ContinueOnError)
	flags.SetOutput(errs)
	common := addCommon(flags)
	tokenFile := flags.String("token-file", "", "the report-only token file of the session (see `cistore token`)")
	cachePath := flags.String("cache", "", "the account's one cache file, shared by every reporter on the account")
	every := flags.Duration("every", reportEvery, "the time between reports")
	within := flags.Duration("exit-within", exitWithin, "all the time the last report takes after the input closes")
	if err := flags.Parse(args); err != nil {
		return usageError(err.Error())
	}
	if *tokenFile == "" || *cachePath == "" {
		return usageError("report needs --token-file and --cache")
	}
	o, err := common.options(errs, now())
	if err != nil {
		return err
	}
	r := &reporter{
		cache: *cachePath, every: *every, exitWithin: *within, now: now,
		readFor: cycleReadLimit, sendFor: cycleSendLimit,
		read: func(from sessionsInput) (readResult, error) {
			read := o
			read.now = now()
			return readSessions(read, from)
		},
		send:  func(ctx context.Context, msg []byte) error { return jobtoken.Send(ctx, *tokenFile, "report", msg) },
		notes: &notes{say: func(line string) { fmt.Fprintln(errs, line) }},
	}
	closed := make(chan struct{})
	go func() {
		io.Copy(io.Discard, in)
		close(closed)
	}()
	r.run(closed)
	return nil
}

type reporter struct {
	cache             string
	every, exitWithin time.Duration
	readFor, sendFor  time.Duration
	now               func() time.Time
	read              func(sessionsInput) (readResult, error)
	send              func(ctx context.Context, msg []byte) error
	notes             *notes
}

// run reports until closed is: a cycle in progress is given up (the last pair is what counts then).
func (r *reporter) run(closed <-chan struct{}) {
	for {
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			select {
			case <-closed:
				cancel()
			case <-ctx.Done():
			}
		}()
		r.cycle(ctx, "working", false, r.readFor, r.sendFor)
		cancel()
		select {
		case <-closed:
			r.last()
			return
		case <-time.After(r.every):
		}
	}
}

// last is the pair sent when the input closes, within exitWithin in all: the read and the lock get a third of it, each
// message just under a third. A read or a lock that has not finished in time leaves the cache as it stands.
func (r *reporter) last() {
	ctx, cancel := context.WithTimeout(context.Background(), r.exitWithin)
	defer cancel()
	r.cycle(ctx, "idle", true, r.exitWithin/3, r.exitWithin*3/10)
}

// cycle is one read, then the state report and the usage (final: the last of the session, on which serve stores it).
// What goes wrong becomes a reason for the notes, never a traceback; a read that fails sends the cache as it stands.
func (r *reporter) cycle(ctx context.Context, state string, final bool, readFor, sendFor time.Duration) {
	readCtx, cancel := context.WithTimeout(ctx, readFor)
	entries, err := refresh(readCtx, r.cache, r.now, r.read)
	cancel()
	reason := ""
	if err != nil {
		entries, reason = entriesOf(loadCache(r.cache)), "the account's sessions could not be read"
	}
	at := r.now()
	messages := []func() (string, error){
		func() (string, error) { return stateReport(entries, state, r.every, at) },
		func() (string, error) { return usageReport(entries, final, at) },
	}
	for _, message := range messages {
		line, err := message()
		if err == nil {
			sendCtx, cancel := context.WithTimeout(ctx, sendFor)
			err = r.send(sendCtx, []byte(line))
			cancel()
		}
		if err != nil && reason == "" {
			reason = reasonOf(err)
		}
	}
	if ctx.Err() == nil || final { // a cycle given up because the input closed says nothing: the last pair follows
		r.notes.note(reason)
	}
}

// reasonOf is what a failed send is called in the one line it earns: never the broker's own words.
func reasonOf(err error) string {
	var refused jobtoken.Refused
	if errors.As(err, &refused) {
		return "the broker refused a report"
	}
	return err.Error()
}

// notes says one line at the first failure and one when sends work again, never one a minute.
type notes struct {
	say     func(string)
	failing bool
}

func (n *notes) note(reason string) {
	switch {
	case reason != "" && !n.failing:
		n.say("model-use report: the model use is not reaching the broker (" + reason + "); the session goes on")
	case reason == "" && n.failing:
		n.say("model-use report: the model use reaches the broker again")
	}
	n.failing = reason != ""
}

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/interrupt"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule/check"
)

// A scheduled job on a product box, its suite or one of its checks: the central daemon's scheduler starts it with its job
// id and release, and reads its answer, the job.json it leaves, as internal/landing/boxjob says.

// scheduledLine is the box's line for the central daemon's request of a scheduled job. run is false when the job ends at
// once with code: a request that cannot be read, or one of another release or version, which is waited on.
func scheduledLine(box *productBox, command string, asked []string, say func(string), errs io.Writer) (line boxLine, code int, run bool) {
	req, bad := boxjob.ParseScheduled(asked)
	other := errors.Is(bad, boxjob.ErrOtherVersion)
	if req.Job == "" || (bad != nil && !other) {
		fmt.Fprintf(errs, "landing %s: %v\n", command, bad)
		return line, landing.ExitUsage, false
	}
	line = box.line(req.Job, say)
	switch {
	case other:
		return line, line.wait(boxjob.OtherRelease, bad.Error()), false
	case req.Refusal(box.release) != "":
		return line, line.wait(req.Refusal(box.release), fmt.Sprintf("the request is of Factory release %s and this box runs %q", req.Release, box.release)), false
	}
	return line, 0, true
}

// answered keeps the answer the job left in file in the job's own folder of the log store, where the central daemon
// reads it, and says the job has ended; an answer that could not be kept travels with the end.
func (b *productBox) answered(ctx context.Context, o options, line boxLine, file string) {
	var end boxjob.End
	if data, err := os.ReadFile(file); err == nil {
		if err := b.keepAnswer(ctx, o, boxjob.AnswerKey(line.job), data); err != nil {
			line.say(fmt.Sprintf("the job's answer could not be written to ci-logs: %v", err))
			if boxjob.CheckResult(data) == nil {
				end.Result = data
			}
		}
	}
	line.end(end)
}

// keepAnswer puts data at key, under the job's token.
func (b *productBox) keepAnswer(ctx context.Context, o options, key string, data []byte) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordLimit) // an interrupted run still leaves it
	defer cancel()
	tmp, err := os.MkdirTemp(b.tokens, "answer-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := os.WriteFile(filepath.Join(tmp, path.Base(key)), data, 0o600); err != nil {
		return err
	}
	return landing.CistoreSpec{Program: o.cistore, Config: o.cistoreConfig, Secrets: o.secrets, TokenDir: b.tokens}.Store().PutDir(ctx, path.Dir(key), tmp)
}

// boxSuite is `landing suite` on a product box: the suite of the tip of the clone's target, answered to the central
// daemon.
func boxSuite(o options, asked []string, out, errs io.Writer) int {
	box, err := openProductBox(o)
	if err != nil {
		fmt.Fprintf(errs, "landing suite: %v\n", err)
		return landing.ExitUsage
	}
	ctx, stop := interrupt.Context()
	defer stop()
	say := func(line string) { fmt.Fprintln(out, line) }
	line, code, run := scheduledLine(box, "suite", asked, say, errs)
	if !run {
		return code
	}
	started := time.Now().UTC()
	leave, err := box.enter(ctx, o, "")
	defer leave()
	if errors.Is(err, landing.ErrCloneBusy) {
		return line.wait(boxjob.CloneBusy, err.Error())
	}
	var runner landing.Job
	if err == nil {
		runner, err = newJob(o, "suite", say, box)
	}
	var doc landing.Document
	if err != nil {
		doc = unstarted(o, "suite", landing.Request{}, started, err)
	} else {
		doc = runner.Suite(ctx, o.target, true)
	}
	code = finish("suite", o, landing.Request{}, doc, started, out, errs)
	box.answered(ctx, o, line, filepath.Join(o.dir, suiteFolder, check.AnswerName))
	return code
}

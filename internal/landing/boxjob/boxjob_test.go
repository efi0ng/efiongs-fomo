package boxjob_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/jobtoken"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/pool/pooltest"
)

// A request travels as the arguments of a start that the job service's patterns allow, and a daemon that missed the end
// gets the same request, and so the run id and the record's place, from the service's own record of the job. An argument
// outside the patterns starts nothing, and the refusal says the words a daemon of another release reads as "wait".
func TestARequestTravelsAsArgumentsAndComesBackFromTheJobServicesRecord(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	nc := pooltest.Connect(t, pooltest.Server(t, ""))
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	config := jobs.Config{GraceSeconds: 1, LogDir: t.TempDir(), Kinds: map[string]jobs.Kind{"pr-test": {
		Command: []string{"git", "version", "--"}, Dir: t.TempDir(), TimeLimitSeconds: 30, ArgsMatch: boxjob.ArgsMatch}}}
	m, err := jobs.Open(ctx, jobs.Options{Config: config, JS: js, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); m.Wait() }()

	req := boxjob.Request{
		Request: landing.Request{Job: "pr-test-" + strings.Repeat("a", 40) + "-2", Try: 2, Head: strings.Repeat("a", 40), Base: strings.Repeat("b", 40),
			Branch: "wip/plan-x", PR: 42, Plan: "plan-x", Target: "main", AcceptFlaky: true},
		Release: "v0.20261226.4", Started: time.Date(2026, 12, 26, 10, 11, 12, 0, time.UTC), Parent: strings.Repeat("c", 40), ParentPassed: strings.Repeat("d", 40),
	}
	if started := m.Start(ctx, jobs.StartIn{ID: req.Job, Kind: "pr-test", Args: req.Args()}); !started.OK {
		t.Fatal(started.Error)
	}
	record := m.Get(ctx, req.Job)
	back, err := boxjob.ParseArgs(record.Job.Args)
	if err != nil || !reflect.DeepEqual(back, req) {
		t.Fatalf("%+v, %v", back, err)
	}
	if id := back.RunID(); id != "20261226-101112-plan-x-aaaaaaa" || boxjob.RecordKey(id) != "runs/"+id+"/record.json" {
		t.Errorf("run id %q", id)
	}
	long := req
	long.Plan = "Fomo_" + strings.Repeat("long-words-", 8)
	if id := long.RunID(); !jobtoken.ValidID(id) || !strings.HasPrefix(id, "20261226-101112-fomo-long-") || !strings.HasSuffix(id, "-aaaaaaa") {
		t.Errorf("a long plan's run id %q", id)
	}

	for _, arg := range []string{"--dir=/tmp", "--request-branch=x y", "--request-head=abc", "--request-new-field=1"} {
		got := m.Start(ctx, jobs.StartIn{ID: "other", Kind: "pr-test", Args: []string{arg}})
		if got.OK || !strings.Contains(got.Error, jobs.ArgumentNotAllowed) {
			t.Errorf("%s: %+v", arg, got)
		}
	}
	later := append(req.Args()[1:], "--request-version=2", "--request-new-field=1")
	if got, err := boxjob.ParseArgs(later); !errors.Is(err, boxjob.ErrOtherVersion) || got.Job != req.Job {
		t.Errorf("another version: %+v, %v", got, err)
	}
}

// A box's messages are untrusted: a stage or an end of another job, over its size or with anything but plain values is
// refused.
func TestABoxsStagesAndEndsAreCheckedBeforeTheyAreRead(t *testing.T) {
	encode := func(v any) []byte { data, _ := json.Marshal(v); return data }
	stage := boxjob.NewStage("j-1", "card dropped ("+strings.Repeat("x\n", 300), "2026-12-26T10:11:12.000000+00:00", 40)
	if got, err := boxjob.DecodeStage(encode(stage), "j-1"); err != nil || *got.Percent != 40 || strings.Contains(got.Stage, "\n") {
		t.Fatalf("%+v, %v", got, err)
	}
	over, words, when := stage, stage, stage
	hundred := 101
	over.Percent, words.Stage, when.Started = &hundred, "two\nlines", "soon"
	for name, data := range map[string][]byte{"percent": encode(over), "words": encode(words), "time": encode(when), "job": encode(boxjob.NewStage("j-2", "a", stage.Started, -1)),
		"size": []byte(`{"v":1,"job":"j-1","stage":"` + strings.Repeat("a", boxjob.MaxStageBytes) + `"}`), "text": []byte("renting")} {
		if got, err := boxjob.DecodeStage(data, "j-1"); err == nil {
			t.Errorf("stage %s: taken as %+v", name, got)
		}
	}
	good := boxjob.End{V: boxjob.Version, Job: "j-1", RunID: "20261226-101112-plan-x-aaaaaaa", Result: json.RawMessage(`{"outcome":"stopped"}`)}
	if _, err := boxjob.DecodeEnd(encode(good), "j-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := boxjob.DecodeEnd(encode(boxjob.End{V: 2, Job: "j-1", Wait: boxjob.OtherRelease}), "j-1"); err != nil {
		t.Errorf("a box of another version says wait: %v", err)
	}
	id, word, result, huge := good, good, good, good
	id.RunID, word.Wait, result.Result = "../jobs", "later", json.RawMessage(`[1]`)
	huge.Result = json.RawMessage(`{"a":"` + strings.Repeat("a", boxjob.MaxResultBytes) + `"}`)
	for name, data := range map[string][]byte{"run id": encode(id), "word": encode(word), "result": encode(result), "size": encode(huge)} {
		if _, err := boxjob.DecodeEnd(data, "j-1"); err == nil {
			t.Errorf("end %s: taken", name)
		}
	}
}

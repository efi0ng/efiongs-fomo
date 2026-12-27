package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
)

const releaseTOML = `linear_team = "ACME"

[daemon]
owner = "o"
accept_label = "a"
result_marker = "r"
review_marker = "v"
head_result_marker = "h"
session_bot = "b"

[[daemon.check]]
name = "watch"
command = ["the-program", "--json"]
labels = ["Bug"]
priority = "high"
`

// Claim 5: the command is the one the installed release lists under the name and runs in the release, the product's
// clone on its box; a name it does not list, or a command on the command line, is refused and writes nothing.
func TestTheCheckRunsOnlyTheCommandOfTheReleasesSettings(t *testing.T) {
	w := newBoxWorld(t)
	dir := w.jobDir
	var ran []landing.Command
	run := func(_ context.Context, c landing.Command) landing.Result {
		ran = append(ran, c)
		return landing.Result{Stdout: `{"summary":"0 gone"}`}
	}
	now := func() time.Time { return time.Date(2026, 12, 1, 4, 0, 0, 0, time.UTC) }
	box := append([]string{"--release", w.clone, "--target", "main", "--box-jobs", w.config, "--factory", w.factory}, w.flags[len(w.flags)-4:]...)
	box = append(box, boxjob.Scheduled{Job: "check-downloads-example-product-20261201", Release: w.request.Release}.Args()...)
	check := func(args ...string) []string { return append(args, box...) }
	for _, args := range [][]string{check("nope", "--dir", dir), check("downloads", "--dir", dir, "--command", "evil"),
		check("downloads"), check("--dir", dir), check("downloads", "extra", "--dir", dir)} {
		var errs bytes.Buffer
		if code := scheduledCheck(args, &errs, run, now); code != landing.ExitUsage || errs.Len() == 0 || len(ran) != 0 {
			t.Errorf("%v: exit %d, ran %v, errors %q", args, code, ran, errs.String())
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("a refused check wrote %v", entries)
	}
	var errs bytes.Buffer
	if code := scheduledCheck(check("downloads", "--dir", dir), &errs, run, now); code != 0 || len(ran) != 1 ||
		strings.Join(ran[0].Argv, " ") != "sh tools/check.sh" || ran[0].Dir != w.clone {
		t.Fatalf("exit %d, ran %+v, errors %q", code, ran, errs.String())
	}
	if data, err := os.ReadFile(filepath.Join(dir, boxCheckFolder, "downloads", "job.json")); err != nil || !strings.Contains(string(data), `"summary": "0 gone"`) {
		t.Errorf("the answer: %q %v", data, err)
	}
}

// A check named like a folder the daemon's job folder already uses is refused when the daemon is built, so `daemon
// check` says so; one the settings do not list is too.
func TestACheckNamedLikeADaemonFolderOrNotListedIsRefused(t *testing.T) {
	e := daemon.Entry{Dir: t.TempDir(), Checkout: t.TempDir()}
	facts := queue.Facts{Checks: []queue.Check{{Name: landing.SuiteFolder, Command: []string{"p"}, Priority: "low"}, {Name: "watch", Command: []string{"p"}, Priority: "low"}}}
	for _, name := range append(daemon.Reserved(), "missing") {
		if _, err := checkTask(e.Checkout, e, facts, name, func(string) {}); err == nil {
			t.Errorf("%s: the check was accepted", name)
		}
	}
	if err := os.WriteFile(filepath.Join(e.Checkout, "factory.toml"), []byte(releaseTOML), 0o644); err != nil {
		t.Fatal(err)
	}
	if task, err := checkTask(e.Checkout, e, facts, "watch", func(string) {}); err != nil || task == nil {
		t.Errorf("a sound check: %v", err)
	}
}

package update_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/agentproject"
	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/update"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/selfupdate"
)

const (
	oldRelease = "v1.0.0"
	newRelease = "v1.1.0"
)

// box is a product box on fakes: its folders are temporary, its Factory folder holds the old release.
type box struct {
	t *testing.T
	*cibox.Box
	ran []string
	// jobs are the job service's answers, one for each question; the last repeats.
	jobs      [][]daemon.Job
	failSetUp bool
	// failNote leaves a folder where the running release is noted, so the note cannot be written.
	failNote bool
}

func newBox(t *testing.T) *box {
	t.Helper()
	b := &box{t: t, Box: cibox.FactoryProductBox()}
	b.Folders.App, b.Folders.Daemon = t.TempDir(), t.TempDir()
	b.place(oldRelease)
	return b
}

func (b *box) place(release string) {
	dir := filepath.Join(b.Folders.App, ".fomo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "placed.json"), []byte(`{"package":"`+release+`"}`), 0o644); err != nil {
		b.t.Fatal(err)
	}
}

// placed is the release the Factory's folder holds.
func (b *box) placed() string {
	data, err := os.ReadFile(filepath.Join(b.Folders.App, ".fomo", "placed.json"))
	if err != nil {
		b.t.Fatal(err)
	}
	return strings.Trim(strings.TrimPrefix(string(data), `{"package":`), `"}`)
}

func (b *box) Running(context.Context) ([]daemon.Job, error) {
	if len(b.jobs) == 0 {
		return nil, nil
	}
	now := b.jobs[0]
	if len(b.jobs) > 1 {
		b.jobs = b.jobs[1:]
	}
	return now, nil
}

func (b *box) update() selfupdate.Record {
	b.t.Helper()
	err := update.Run(context.Background(), b.Box, update.Deps{
		Newest: func(context.Context) (string, error) { return newRelease, nil },
		Jobs:   b,
		Exec: func(_ context.Context, _ string, argv ...string) (int, string) {
			if slices.Contains(argv, "fomo-agents") {
				b.ran = append(b.ran, "install")
				b.place(newRelease)
				return 0, ""
			}
			b.ran = append(b.ran, strings.Join(argv, " ")+" on "+b.placed())
			if b.failNote && b.placed() == newRelease {
				note := filepath.Join(b.Folders.App, agentproject.RunningFile)
				if err := os.RemoveAll(note); err != nil {
					b.t.Fatal(err)
				}
				if err := os.Mkdir(note, 0o755); err != nil {
					b.t.Fatal(err)
				}
			}
			if b.failSetUp && b.placed() == newRelease {
				return 1, "the product's script failed"
			}
			return 0, ""
		},
		Now: time.Now,
		Say: func(string) {},
	})
	if err != nil {
		b.t.Fatal(err)
	}
	var rec selfupdate.Record
	data, err := os.ReadFile(filepath.Join(b.Folders.Daemon, selfupdate.ToolsFile))
	if err != nil || json.Unmarshal(data, &rec) != nil {
		b.t.Fatalf("the record: %v %s", err, data)
	}
	return rec
}

// A product box takes a newer Factory release only while it runs no job, a job started during the install among them,
// by its provisioning service; a release whose set-up fails is taken back, the old one set up again and the new one not
// tried again. A release whose running note cannot be written is taken back and set up again too. The job that asked for
// the update, still listed as it ends, holds nothing back.
func TestAProductBoxUpdateWaitsForJobsAndPutsTheOldReleaseBack(t *testing.T) {
	ask := daemon.Job{ID: "box-update-1", Kind: boxjob.UpdateKind("example-product"), State: "running"}
	job := []daemon.Job{ask, {ID: "pr-test-1", Kind: "pr-test-example-product", State: "running"}}
	const setUp = "sudo -n /usr/bin/systemctl start factory-provision.service on "

	busy := newBox(t)
	busy.jobs = [][]daemon.Job{job}
	if rec := busy.update(); len(busy.ran) != 0 || busy.placed() != oldRelease || *rec.Package != oldRelease {
		t.Errorf("with a job running: ran %v on %s", busy.ran, busy.placed())
	}

	late := newBox(t)
	late.jobs = [][]daemon.Job{nil, nil, job}
	if late.update(); !slices.Equal(late.ran, []string{"install"}) || late.placed() != oldRelease {
		t.Errorf("with a job started during the install: ran %v on %s", late.ran, late.placed())
	}

	quiet := newBox(t)
	quiet.jobs = [][]daemon.Job{{ask}}
	if rec := quiet.update(); !slices.Equal(quiet.ran, []string{"install", setUp + newRelease}) || *rec.Package != newRelease {
		t.Errorf("with only the update's own ask: ran %v, record %+v", quiet.ran, rec)
	}

	failing := newBox(t)
	failing.failSetUp = true
	rec := failing.update()
	if !slices.Equal(failing.ran, []string{"install", setUp + newRelease, setUp + oldRelease}) || failing.placed() != oldRelease ||
		*rec.Package != oldRelease || rec.PackageFailure == nil || rec.PackageFailure.Package != newRelease {
		t.Errorf("a failed set-up: ran %v on %s, record %+v", failing.ran, failing.placed(), rec)
	}
	failing.ran = nil
	if failing.update(); len(failing.ran) != 0 {
		t.Errorf("the refused release was tried again: %v", failing.ran)
	}

	unnoted := newBox(t)
	unnoted.failNote = true
	if unnoted.update(); !slices.Equal(unnoted.ran, []string{"install", setUp + newRelease, setUp + oldRelease}) || unnoted.placed() != oldRelease {
		t.Errorf("a note that cannot be written: ran %v on %s", unnoted.ran, unnoted.placed())
	}
}

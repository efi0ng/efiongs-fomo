package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule/audit"
	"github.com/efi0ng/efiongs-fomo/internal/landing/selfupdate"
	"github.com/efi0ng/efiongs-fomo/internal/pool/client"
)

// The central daemon's side of its projects' product boxes.

// boxJobs is the job service of each product box the file's projects name, reached at the broker the daemon's job service
// file names, with the daemon's job caller login. Nothing connects until a box is asked.
func boxJobs(host daemon.Host) map[string]*daemon.BoxJobs {
	boxes := map[string]*daemon.BoxJobs{}
	for _, e := range host.Projects {
		if boxes[e.Box] != nil {
			continue
		}
		boxes[e.Box] = &daemon.BoxJobs{Box: e.Box, Dial: func() (*nats.Conn, error) {
			cfg, err := jobs.LoadConfig(host.Service.Config)
			if err != nil {
				return nil, err
			}
			return client.Connect(cfg.Broker.URL, host.Service.Credentials, "landing daemon", nats.MaxReconnects(-1))
		}}
	}
	return boxes
}

// askBoxUpdates asks each product box once, as the daemon starts, for its own update. It holds nothing up: the wait it
// gives returns once every box has answered or been given up on. A daemon with no [update] table asks none.
func askBoxUpdates(up *selfupdate.Updater, boxes map[string]*daemon.BoxJobs, say func(string)) (wait func()) {
	var asks sync.WaitGroup
	if up != nil {
		for name, box := range boxes {
			asks.Go(func() {
				if err := box.AskUpdate(context.Background(), time.Now()); err != nil {
					say("the product box " + name + " could not be asked for its update: " + err.Error())
				} else {
					say("asked the product box " + name + " for its update")
				}
			})
		}
	}
	return asks.Wait
}

func asServices(boxes map[string]*daemon.BoxJobs) map[string]daemon.JobService {
	services := map[string]daemon.JobService{}
	for name, box := range boxes {
		services[name] = box
	}
	return services
}

// boxSchedules are the schedules of a project: its suite when it has a [daemon.suite]
// table and each [[daemon.check]], on its box's kinds, beside those the daemon's file gives (the map caretaker's). The
// daemon reads them from the project's copy because root, which writes the daemon's file, reads no product file; the
// file holds their periods. One with no period there, or 0, is off.
func boxSchedules(e daemon.Entry, facts queue.Facts) []daemon.Schedule {
	all := slices.Clone(e.Schedule)
	add := func(name, kind, task, setting string) {
		all = append(all, daemon.Schedule{Name: name, Kind: kind, Days: e.Periods[setting], Task: task})
	}
	if facts.Suite != nil {
		add(daemon.SuiteSchedule, boxjob.SuiteKind(e.Box), daemon.TaskSuite, daemon.SuiteSetting)
	}
	for _, c := range facts.Checks {
		add(c.Name, boxjob.CheckKind(e.Box, c.Name), daemon.TaskCheck+c.Name, daemon.CheckSetting(c.Name))
	}
	return all
}

// onBox are the job service of a product box for the scheduler, by the name of each schedule that runs there.
func onBox(e daemon.Entry, box *daemon.ProductBox, say func(string)) map[string]daemon.JobService {
	on := map[string]daemon.JobService{}
	remote := daemon.ScheduledJobs{Box: box.Jobs, Records: box.Records, LogPrefix: box.LogPrefix, Release: box.Release,
		Dir: e.Dir, Folders: map[string]string{}, Passes: box.Passes, Say: say}
	for _, sc := range e.Schedule {
		if name, ok := daemon.CheckName(sc.Task); ok {
			remote.Folders[sc.Kind] = name
		} else if sc.Task == daemon.TaskSuite {
			remote.Folders[sc.Kind] = landing.SuiteFolder
		} else {
			continue
		}
		on[sc.Name] = remote
	}
	return on
}

// holdAudits makes the project's map caretaker wait for its product box, though its job runs beside the daemon: nothing
// of a product runs or is filed while its box does not answer.
func holdAudits(tasks map[string]schedule.Task, box *daemon.ProductBox) {
	for _, t := range tasks {
		if at, ok := t.(*audit.Task); ok {
			at.Unavailable = daemon.ScheduledJobs{Box: box.Jobs}.Unavailable
		}
	}
}

// noteSchedules writes the schedules the daemon took for a project, for `ci-box status`.
func noteSchedules(dir string, schedules []daemon.Schedule) error {
	data, err := json.Marshal(schedules)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, daemon.SchedulesNote)
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return nil
	}
	return os.WriteFile(path, data, 0o644)
}

// remoteBox is what the loop of e needs of its product box.
func remoteBox(host daemon.Host, e daemon.Entry, boxes map[string]*daemon.BoxJobs, gh *githubapp.Client) *daemon.ProductBox {
	return &daemon.ProductBox{
		Jobs: boxes[e.Box], LogPrefix: e.LogPrefix, Commits: gh.PullCommits,
		// The daemon file's load refuses a box with no log store.
		Records: landing.Cistore{Program: host.LogStore.Program, Config: host.LogStore.Config, Secrets: host.LogStore.Secrets, Run: landing.ExecRunner},
		// The release the daemon noted for the Factory's own folder: a product's copy is data and says nothing of it.
		Release: func() string {
			if host.Update == nil {
				return ""
			}
			return landing.FactoryRelease(host.Update.Release)
		},
	}
}

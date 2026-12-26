package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"

	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/boxjob"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/pool/client"
)

// The central daemon's side of the projects whose test runs on a product box.

// boxJobs is the job service of each product box the file's projects name, reached at the broker the daemon's job service
// file names, with the daemon's job caller login. Nothing connects until a box is asked.
func boxJobs(host daemon.Host) map[string]*daemon.BoxJobs {
	boxes := map[string]*daemon.BoxJobs{}
	for _, e := range host.Projects {
		if e.Box == "" || boxes[e.Box] != nil {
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

func asServices(boxes map[string]*daemon.BoxJobs) map[string]daemon.JobService {
	services := map[string]daemon.JobService{}
	for name, box := range boxes {
		services[name] = box
	}
	return services
}

// boxSchedules are the schedules of a project whose product box runs its code: its suite when it has a [daemon.suite]
// table and each [[daemon.check]], on its box's kinds, beside those the daemon's file gives (the map caretaker's). The
// daemon reads them from the project's copy because root, which writes the daemon's file, reads no product file; the
// file holds their periods. Those with a period of 0 are off. Without a box they are the file's alone.
func boxSchedules(e daemon.Entry, facts queue.Facts) []daemon.Schedule {
	all := slices.Clone(e.Schedule)
	if e.Box == "" {
		return all
	}
	add := func(name, kind, task, setting string) {
		days, set := e.Periods[setting]
		if !set {
			days = daemon.DefaultDays
		}
		all = append(all, daemon.Schedule{Name: name, Kind: kind, Days: days, Task: task})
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
	if box == nil {
		return on
	}
	remote := daemon.ScheduledJobs{Box: box.Jobs, Records: box.Records, LogPrefix: box.LogPrefix, Release: box.Release,
		Dir: e.Dir, Folders: map[string]string{}, Say: say}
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

// noteSchedules writes the schedules the daemon took for a project of a product box, for `ci-box status`.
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

// remoteBox is what the loop of e needs of its product box, nil when its test is a job beside the daemon.
func remoteBox(host daemon.Host, e daemon.Entry, boxes map[string]*daemon.BoxJobs, gh *githubapp.Client) *daemon.ProductBox {
	if e.Box == "" {
		return nil
	}
	return &daemon.ProductBox{
		Jobs: boxes[e.Box], LogPrefix: e.LogPrefix, Commits: gh.PullCommits,
		// A box with a project has a log store: the daemon file's load refuses one without.
		Records: landing.Cistore{Program: host.LogStore.Program, Config: host.LogStore.Config, Secrets: host.LogStore.Secrets, Run: landing.ExecRunner},
		// The release the daemon noted for the Factory's own folder: a product's copy is data and says nothing of it.
		Release: func() string {
			if host.Update == nil || host.Update.Release == "" {
				return ""
			}
			return landing.FactoryRelease(host.Update.Release)
		},
	}
}

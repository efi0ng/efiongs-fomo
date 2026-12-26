package main

import (
	"github.com/nats-io/nats.go"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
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

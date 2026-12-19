package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule/suite"
	"github.com/efi0ng/efiongs-fomo/internal/linear"
	"github.com/efi0ng/efiongs-fomo/internal/quality"
)

// scheduleTasks are the tasks of a project's schedules that ask for one, by schedule name: the scheduled full suite,
// whose settings are the project's [daemon.suite] and whose clone, settings and team are the project's own.
func scheduleTasks(e daemon.Entry, facts queue.Facts, store schedule.Store, folder string, say func(string)) (map[string]schedule.Task, error) {
	tasks := map[string]schedule.Task{}
	for _, sc := range e.Schedule {
		if sc.Task != daemon.TaskSuite {
			continue
		}
		if facts.Suite == nil {
			return nil, fmt.Errorf("schedule %s: the suite task needs a [daemon.suite] table in the project's factory.toml", sc.Name)
		}
		settings, err := quality.Load(e.Checkout, "")
		if err != nil {
			return nil, fmt.Errorf("schedule %s: the suite task needs the project's [quality] table: %w", sc.Name, err)
		}
		var tracker suite.Tracker
		home, _ := os.UserHomeDir()
		if client, err := linear.ClientFromEnv(linear.NewEnv(os.Environ(), home, e.Checkout)); err != nil {
			tracker = suite.Unavailable{Err: err}
		} else {
			tracker = suite.LinearTracker{Client: client, Team: settings.LinearTeam, Labels: facts.Suite.Labels, Priority: facts.Suite.Priority}
		}
		task := suite.New(store, suite.GitSource{Work: e.Work, Target: facts.Target, Settings: settings}, tracker, e.LogPrefix, folder,
			filepath.Join(e.Dir, landing.SuiteFolder))
		task.Hour, task.Team, task.Target, task.Say = facts.Suite.Hour, settings.LinearTeam, facts.Target, say
		tasks[sc.Name] = task
	}
	return tasks, nil
}

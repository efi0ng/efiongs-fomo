package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule/check"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule/suite"
	"github.com/efi0ng/efiongs-fomo/internal/linear"
	"github.com/efi0ng/efiongs-fomo/internal/quality"
)

// scheduleTasks are the tasks of a project's schedules that ask for one, by schedule name: the scheduled full suite,
// whose settings are the project's [daemon.suite] and whose clone, settings and team are the project's own, the map caretaker
// (task "map-caretaker", whose settings are [[daemon.caretaker]]), and a project's own check (task "check:NAME"), whose settings are
// its [[daemon.check]].
func scheduleTasks(host daemon.Host, e daemon.Entry, facts queue.Facts, store schedule.Store, folder string, clients githubClients, say func(string)) (map[string]schedule.Task, error) {
	tasks := map[string]schedule.Task{}
	login := loginFolder(host, e)
	for _, sc := range e.Schedule {
		if name, ok := daemon.CheckName(sc.Task); ok {
			task, err := checkTask(login, e, facts, name, say)
			if err != nil {
				return nil, fmt.Errorf("schedule %s: %w", sc.Name, err)
			}
			tasks[sc.Name] = task
			continue
		}
		if sc.Task == daemon.TaskAudit {
			task, err := auditTask(login, e, facts, sc, store, folder, clients, say)
			if err != nil {
				return nil, err
			}
			tasks[sc.Name] = task
			continue
		}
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
		tracker := linearTracker(login, settings.LinearTeam, facts.Suite.Labels, facts.Suite.Priority)
		task := suite.New(store, suite.GitSource{Work: e.Work, Target: facts.Target, Settings: settings}, tracker, e.LogPrefix, folder,
			filepath.Join(e.Dir, landing.SuiteFolder))
		task.Hour, task.Team, task.Target, task.Say = facts.Suite.Hour, settings.LinearTeam, facts.Target, say
		tasks[sc.Name] = task
	}
	return tasks, nil
}

// loginFolder is the folder whose `.env` names the daemon's own logins: the Factory's release folder where the daemon's
// file names one (a central Droplet, whose projects' copies are only data), else the project's copy.
func loginFolder(host daemon.Host, e daemon.Entry) string {
	if host.Update != nil && host.Update.Release != "" {
		return host.Update.Release
	}
	return e.Checkout
}

// linearTracker files into the team with the Linear login of the daemon's environment and of the folder from; with none,
// every filing fails with the reason and is tried again, so a login set up later files what waited.
func linearTracker(from, team string, labels []string, priority string) suite.Tracker {
	home, _ := os.UserHomeDir()
	client, err := linear.ClientFromEnv(linear.NewEnv(os.Environ(), home, from))
	if err != nil {
		return suite.Unavailable{Err: err}
	}
	return suite.LinearTracker{Client: client, Team: team, Labels: labels, Priority: priority}
}

// checkTask is the task of the check NAME of the project's factory.toml. A name the daemon's job folder already uses is
// refused: the check would write over it.
func checkTask(login string, e daemon.Entry, facts queue.Facts, name string, say func(string)) (schedule.Task, error) {
	if slices.Contains(daemon.Reserved(), name) {
		return nil, fmt.Errorf("the check %s is named like a folder the daemon already uses in %s", name, e.Dir)
	}
	i := slices.IndexFunc(facts.Checks, func(c queue.Check) bool { return c.Name == name })
	if i < 0 {
		return nil, fmt.Errorf("the project's factory.toml has no [[daemon.check]] named %s", name)
	}
	team, err := queue.LinearTeam(e.Checkout)
	if err != nil {
		return nil, err
	}
	c := facts.Checks[i]
	task := check.New(name, e.Dir, linearTracker(login, team, c.Labels, c.Priority))
	task.Say = say
	return task, nil
}

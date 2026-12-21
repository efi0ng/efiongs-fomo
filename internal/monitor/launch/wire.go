package launch

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/project"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/words"
)

// httpTimeout bounds one answer of a provider or of GitHub.
const httpTimeout = 30 * time.Second

// wiring is what the settings make of the Monitor: the readings with their pace, the wakes, and the words' setup.
type wiring struct {
	sources  []sources.Scheduled
	wakes    []sources.Wake
	setup    words.Setup
	problems []string // each project or part of the settings the Monitor could not use, in words
}

// wire reads each listed project's own settings from its checkout and makes the real readings. A project whose checkout cannot be read is
// left out and named in the problems (`monitor check` names the same ones); the others are read as they are. logs is the folder of the
// buttons' command logs.
func wire(s settings.Settings, logs, state string, version string) wiring {
	var w wiring
	deps := sources.Deps{
		Droplet: s.Droplet, Secrets: sources.SecretsFrom(s.SecretsFiles), HTTP: &http.Client{Timeout: httpTimeout},
		Tailnet: tailnet.Local{}, SSH: remote.SSH{}, Pool: sources.RealPool(s.BrokerLoginFolder),
		Logs: []sources.LogDir{{FS: os.DirFS(logs)}}, Alive: sources.PidAlive, State: state, Accounts: s.BrokerLoginFolder,
		Now: time.Now, Wait: time.Sleep,
	}
	if l := s.DailyLimits; l != nil {
		deps.Limits = sources.Limits{Spend: l.Spend, Model: l.Model}
	}
	facts := map[string]project.Facts{}
	for _, p := range s.Projects {
		f, err := project.Read(p.Checkout, *p.Landing)
		if err != nil {
			w.problems = append(w.problems, fmt.Sprintf("project %s is not read: %v", p.Name, err))
			continue
		}
		deps.Projects = append(deps.Projects, sources.Project{Project: p, Facts: f})
		facts[p.Name] = f
		w.setup.Projects = append(w.setup.Projects, p.Name)
		if b := f.Box; b != nil && b.Name == s.Droplet && w.setup.BoxProject == "" {
			w.setup.BoxProject = p.Name
		}
	}
	w.setup.Names = sources.PodNamesOf(facts)
	w.setup.ReadOnly = true // no button runs yet: a release that brings the buttons says so here
	w.setup.Factory.Monitor.Tag = version
	w.sources, w.wakes = sources.Sources(deps), sources.Wakes(w.setup.Projects)
	return w
}

// commandLogs is the folder of the buttons' command logs in the state folder.
func commandLogs(state string) string { return filepath.Join(state, "logs") }

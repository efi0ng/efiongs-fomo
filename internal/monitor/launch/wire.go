package launch

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/commands"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/project"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/update"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/words"
)

// httpTimeout bounds one answer of a provider or of GitHub.
const httpTimeout = 30 * time.Second

// wiring is what the settings make of the Monitor: the readings with their pace, the wakes, and the words' setup.
type wiring struct {
	sources  []sources.Scheduled
	wakes    []sources.Wake
	setup    words.Setup
	commands commands.Resolver // what each button runs
	problems []string          // each project or part of the settings the Monitor could not use, in words
	notes    []string          // lines for the Monitor's own log only: the window shows none of them
	updates  []update.Project  // the listed projects as the update needs them
}

// newResolver is what resolves each button's command line; the update's commands need no project, so it serves a Monitor whose settings were
// refused too (a newer release may accept the file).
func newResolver(c Config, exe, logs, state string) commands.Resolver {
	return commands.Resolver{Exe: exe, Settings: c.SettingsPath, Logs: logs, State: state, Window: os.Getpid(), Checkouts: map[string]string{}, Identities: map[string]string{}, GOOS: runtime.GOOS,
		NeedLauncher: runtime.GOOS != "windows", Exists: fileExists}
}

// wire reads each listed project's own settings from its checkout and makes the real readings. A project whose checkout cannot be read is
// left out and named in the problems (`monitor check` names the same ones); the others are read as they are. logs is the folder of the
// buttons' command logs; exe is the Monitor's own program and path its settings file, which the hidden commands are given.
func wire(s settings.Settings, c Config, exe, logs, state string) wiring {
	var w wiring
	w.commands = newResolver(c, exe, logs, state)
	deps := sources.Deps{
		Droplet: s.Droplet, Secrets: sources.SecretsFrom(s.SecretsFiles), HTTP: &http.Client{Timeout: httpTimeout},
		Tailnet: tailnet.Local{}, SSH: remote.SSH{}, Pool: sources.RealPool(s.BrokerLoginFolder),
		Logs: []sources.LogDir{{FS: os.DirFS(logs)}}, Alive: sources.PidAlive, State: state, Accounts: s.BrokerLoginFolder,
		Now: time.Now, Wait: time.Sleep,
	}
	if l := s.DailyLimits; l != nil {
		deps.Limits = sources.Limits{Spend: l.Spend, Model: l.Model}
	}
	central, err := project.Central()
	if err != nil {
		w.problems = append(w.problems, fmt.Sprintf("the box file is not read: %v", err))
	}
	deps.Central, deps.CentralErr = central, err
	for _, p := range s.Projects {
		f, err := project.Read(p.Checkout, *p.Landing)
		if err != nil {
			w.problems = append(w.problems, fmt.Sprintf("project %s is not read: %v", p.Name, err))
			continue
		}
		deps.Projects = append(deps.Projects, sources.Project{Project: p, Facts: f})
		w.commands.Checkouts[p.Name] = p.Checkout
		if p.Identity != "" {
			w.commands.Identities[p.Name] = p.Identity
		}
		agents, err := update.Tables(p.Checkout)
		if err != nil {
			w.problems = append(w.problems, fmt.Sprintf("project %s: %v", p.Name, err))
		}
		w.updates = append(w.updates, update.Project{Name: p.Name, Checkout: p.Checkout, Identity: p.Identity, Agents: agents})
		w.setup.Projects = append(w.setup.Projects, p.Name)
	}
	// A central Droplet is no listed project's: its Start and Stop run from the box file's folder. A pod's Drop needs a project's dev
	// pod settings and runs from the first listed project.
	if central != nil && central.Name == s.Droplet {
		w.setup.CentralBox, w.setup.ProductBoxes = central.Name, central.ProductBoxes
		w.commands.BoxFile, w.commands.ProductBoxes = central.File, central.ProductBoxes
		w.setup.BoxOf = map[string]string{}
		for _, p := range central.Products {
			w.setup.BoxOf[strings.ToLower(p.Repository)] = p.Box
		}
		if len(w.setup.Projects) > 0 {
			w.setup.BoxProject, w.commands.DropProject = w.setup.Projects[0], w.setup.Projects[0]
		}
		if launch, there := w.commands.BoxLauncher(); !there {
			w.notes = append(w.notes, fmt.Sprintf("the Droplet's Start and Stop are not offered: the box file's folder has no launcher (%s); `fomo-agents install` there places it", launch))
		}
	}
	w.setup.Names = sources.PodNamesOf(central)
	w.commands.Names = w.setup.Names
	// Windows offers every project's button, a Mac one where the project's checkout holds the launcher; a machine's Remove needs none, and
	// the Droplet's need the box file's launcher on both. Linux has no window, so no button.
	w.setup.ReadOnly = runtime.GOOS != "windows" && runtime.GOOS != "darwin"
	w.setup.Runs = w.commands.Runs
	w.setup.Factory.Monitor.Tag = c.Version
	w.sources, w.wakes = sources.Sources(deps), sources.Wakes(w.setup.Projects)
	return w
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// commandLogs is the folder of the buttons' command logs in the state folder.
func commandLogs(state string) string { return filepath.Join(state, "logs") }

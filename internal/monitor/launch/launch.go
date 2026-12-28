// Package launch starts the Monitor's window: it reads the computer's settings, makes the readings and the model logins, and shows the
// window until it is closed. A start that fails is logged and said in the window or, when no window can open, in a message: never a
// silent exit.
package launch

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/broker"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/commands"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/logins"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/model"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/modelanswer"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/podfeed"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/update"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/window"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/words"
)

// stopWait is how long closing the window waits for the readings in flight: a slow question must not keep the process alive.
const stopWait = 2 * time.Second

// Config is one start: the settings file, the computer it is read for and the Monitor's own release (as "v1.2.3").
type Config struct {
	SettingsPath string
	Env          settings.Env
	Version      string // the Monitor's own version, "v1.2.3"
	Suite        string // the release it was built in (efiongs-fomo's tag), "(devel)" or a pseudo-version for a build that is not a release
}

// Window shows the window until it is closed and returns the exit code: 0, or 1 when the window could not open.
func Window(c Config) int {
	dir := StateDir()
	if err := os.MkdirAll(filepath.Join(dir, "logs"), 0o700); err != nil {
		dir = filepath.Join(os.TempDir(), stateFolderName) // the window still opens, on a profile in the temporary folder
		_ = os.MkdirAll(filepath.Join(dir, "logs"), 0o700)
	}
	release, first := window.OneCopy(model.Title)
	if !first {
		return 0
	}
	defer release()

	m := newMonitor(c, dir)
	if err := window.Run(m.options()); err != nil {
		logLine(dir, "start failed: "+err.Error())
		window.Alert(model.Title, err.Error())
		return 1
	}
	return 0
}

// monitor is one run: the model, the logins and what keeps them going.
type monitor struct {
	dir       string
	app       *model.App
	logins    *logins.Service // nil where the settings name no login folder
	controls  *commands.Controls
	w         wiring
	feed      string // the folder of the feed records and the broker login: the settings' broker login folder
	mu        sync.Mutex
	saveErr   string
	started   string // why the start was not clean, in words
	scheduler *sources.Scheduler
	view      *update.View
	gate      update.Gate
}

func newMonitor(c Config, dir string) *monitor {
	m := &monitor{dir: dir}
	exe, err := os.Executable()
	if err != nil {
		m.started = "the Monitor's own program can't be found, so no button runs: " + err.Error()
	}
	s, err := settings.Load(c.SettingsPath, c.Env)
	if err != nil {
		m.started = err.Error()
		m.w.setup.Refused = true
		m.w.commands = newResolver(c, exe, commandLogs(dir), dir) // the update still runs: a release that accepts the file can come in
	} else {
		m.w = wire(s, c, exe, commandLogs(dir), dir)
		m.feed = s.BrokerLoginFolder
		if len(m.w.problems) > 0 {
			m.started = strings.Join(m.w.problems, "; ")
		}
		if s.LoginFolder != "" {
			m.logins = logins.New(s.LoginFolder, func(line string) { logLine(dir, line) })
		}
	}
	if m.started != "" {
		logLine(dir, m.started)
	}
	for _, line := range m.w.notes {
		logLine(dir, line)
	}
	m.app = model.New(m.w.setup, c.Version)
	m.app.SetSwitches(LoadSwitches(dir))
	m.app.SetStartError(m.started)
	if m.logins != nil {
		m.app.Logins = m.logins.Readings
	}
	m.controls = m.newControls(exe)
	m.newUpdates(c, m.w.updates)
	return m
}

func (m *monitor) options() window.Options {
	return window.Options{
		Dir: m.dir, Title: model.Title,
		Model:            func() any { return m.app.Model() },
		SetHistoryFilter: func(id string) any { return m.app.SetHistoryFilter(id) },
		SetInstallUpdates: func(on bool) any {
			return m.commit(func(s *model.Switches) { s.InstallUpdates = on })
		},
		SetUsePaidKey: func(on bool) any { return m.commit(func(s *model.Switches) { s.UsePaidKey = on }) },
		OpenLink:      m.openLink,
		OpenLog:       m.openLog,
		OnReady:       func(string) { update.MarkReady(m.dir) },
		Press:         m.press,
		Start:         m.start,
	}
}

// commit saves the switches after change and returns the page; a save that failed says so in the page's error and keeps the old
// switches, so the page never shows a switch the file does not hold. A change keeps the other switch as it is.
func (m *monitor) commit(change func(*model.Switches)) model.Page {
	next := m.app.Switches()
	change(&next)
	m.mu.Lock()
	if err := SaveSwitches(m.dir, next); err != nil {
		m.saveErr = "the setting was not saved: " + err.Error()
	} else {
		m.saveErr = ""
		m.app.SetSwitches(next)
	}
	failure := strings.TrimPrefix(m.started+"; "+m.saveErr, "; ")
	failure = strings.TrimSuffix(failure, "; ")
	m.mu.Unlock()
	m.app.SetStartError(failure)
	return m.app.Model()
}

// press is a button: a sign-in runs inside the Monitor, any other button is a command (commands.Controls decides again from the latest
// readings and runs nothing that is not offered).
func (m *monitor) press(id string) string {
	if strings.HasPrefix(id, "update:") {
		return m.pressUpdate(id)
	}
	login, ok := words.SignInLogin(id)
	if !ok {
		return m.controls.Run(id)
	}
	if _, offered := m.app.Offers()[id]; !offered || m.logins == nil || !m.logins.SignIn(login) {
		return "Can't sign in now: it is not offered any more"
	}
	return ""
}

// openLink opens an address the page asked for, when the model has just given it.
func (m *monitor) openLink(url string) {
	if m.app.Model().Links()[url] {
		_ = window.OpenBrowser(url)
	}
}

// openLog opens one command log in the default viewer: a file of that name directly in the logs folder, nothing else.
func (m *monitor) openLog(name string) {
	if matched, _ := filepath.Match("[0-9]*.log", filepath.Base(name)); matched && filepath.Base(name) == name {
		_ = window.OpenBrowser(filepath.Join(commandLogs(m.dir), name))
	}
}

// start runs the readings, the logins and the pods' feeding while the window is open; the function it returns stops them.
func (m *monitor) start(push func()) (stop func()) {
	failures := sources.NewFailureLog(func(line string) { logLine(m.dir, line) })
	scheduler := sources.NewScheduler(m.w.sources, func(results []sources.Result) {
		m.app.SetResults(results)
		push()
	}, m.w.wakes, failures.Note)
	m.setScheduler(scheduler)
	scheduler.Start()
	ended := make(chan struct{})
	go m.updateLoop(ended, push)
	if m.logins != nil {
		m.logins.Changed = push
		go m.logins.Run(ended)
		m.startPods(ended)
	}
	return func() {
		close(ended)
		done := make(chan struct{})
		go func() { scheduler.Stop(); close(done) }()
		select {
		case <-done:
		case <-time.After(stopWait):
		}
	}
}

// startPods feeds the pods of the feed records a token every ten minutes and answers `review`'s request for the login, both on the
// broker login folder the settings name.
func (m *monitor) startPods(stop <-chan struct{}) {
	if m.feed == "" {
		return
	}
	log := func(line string) { logLine(m.dir, line) }
	feeder := &podfeed.Feeder{Dir: m.feed, Token: m.logins.Token, Pool: m.app.PoolPods, Run: podfeed.RealRun, Now: time.Now, Log: log}
	go feeder.Loop(stop)
	answerer := &modelanswer.Answerer{Token: m.logins.Token, UsePaidKey: func() bool { return m.app.Switches().UsePaidKey },
		NoTokenWait: modelanswer.NoTokenWait, Log: log}
	go answerer.Serve(stop, func() (broker.Login, error) { return broker.Read(m.feed) })
}

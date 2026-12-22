// Package model is everything the Monitor's window draws, decided in Go: the words of the latest readings (package words), the tabs, the
// settings panel's words and the foot. The page holds no logic; it draws this model, and the window runs only the buttons it offers.
package model

import (
	"sync"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/words"
)

// Title is the window's name.
const Title = "Factory Monitor"

// Tab is a tab's button; Count is shown beside the name only when something waits for the owner (0 shows none).
type Tab struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// ProviderPriority is the GPU provider order the Settings panel shows: greyed, with its reason in the hover, and saved nowhere.
type ProviderPriority struct {
	Order   []string `json:"order"`
	Enabled bool     `json:"enabled"`
	Hover   string   `json:"hover"`
}

// Switches are the two switches of the Settings panel, as the Monitor saves them on the computer.
type Switches struct {
	InstallUpdates bool `json:"installUpdates"` // the Monitor installs its own updates and the Factory's package when nothing is running
	UsePaidKey     bool `json:"usePaidKey"`     // a pod session may use the paid key when no subscription login is available
}

// DefaultSwitches are what a missing or damaged file reads as: updates on, the paid key off (the paid key is never used without consent).
func DefaultSwitches() Switches { return Switches{InstallUpdates: true} }

// Settings are the Settings panel's words.
type Settings struct {
	Switches
	OffersLogin bool             `json:"offersLogin"` // the paid-key switch is drawn only where the Monitor keeps the model logins
	Providers   ProviderPriority `json:"providers"`
}

// Page is everything the page draws: the header, the warnings and the tabs' words (words.View), the settings and the foot.
type Page struct {
	Title string `json:"title"`
	Error string `json:"error"` // why the start failed, in words; empty when it did not
	words.View
	Tabs     []Tab    `json:"tabs"`
	Settings Settings `json:"settings"`
	Updated  string   `json:"updated"`
	Version  string   `json:"version"`
}

// Build is the page for a view: the tabs count only what waits for the owner (the open pull requests), and History none.
func Build(failure string, view words.View, updated, version string, sw Switches, offersLogin bool) Page {
	merges := 0
	if view.Merges.Pulls.Count != nil {
		merges = *view.Merges.Pulls.Count
	}
	return Page{
		Title: Title, Error: failure, View: view, Updated: updated, Version: words.VersionWords(version),
		Tabs: []Tab{{"now", "Now", 0}, {"merges", "Merges", merges}, {"history", "History", 0}},
		Settings: Settings{Switches: sw, OffersLogin: offersLogin,
			Providers: ProviderPriority{Order: []string{"RunPod", "Vast.ai"}, Enabled: false, Hover: "not connected yet"}},
	}
}

// App is the window's state: the latest readings, History's choice and what the words are decided with.
type App struct {
	Setup      words.Setup
	Version    string                    // the Monitor's own release, as it was built
	StartError string                    // why the start failed, in words
	Clock      func() time.Time          // time.Now unless a test sets it
	Logins     func() []words.LoginState // the model logins' states; nil where the Monitor keeps none
	Factory    func() words.Factory      // the Factory on this computer now; nil: Setup.Factory as it is
	Origin     time.Time                 // when the window came up: how long it has been up is told from it
	mu         sync.Mutex
	switches   Switches // the switches as they are saved (SetSwitches)
	results    []sources.Result
	updated    string
	filter     string // History's choice (words.Filter*): All at each start, kept nowhere
}

// New is an app with no readings yet.
func New(setup words.Setup, version string) *App {
	return &App{Setup: setup, Version: version, Clock: time.Now, Origin: time.Now(), updated: "no readings yet", switches: DefaultSwitches()}
}

// SetSwitches takes the switches as they are saved now, and returns the page.
func (a *App) SetSwitches(sw Switches) Page {
	a.mu.Lock()
	a.switches = sw
	a.mu.Unlock()
	return a.Model()
}

// Switches are the switches the page shows now.
func (a *App) Switches() Switches {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.switches
}

// SetStartError sets the words the page shows as its error: why the start failed, or why a setting was not saved; empty clears them.
func (a *App) SetStartError(text string) {
	a.mu.Lock()
	a.StartError = text
	a.mu.Unlock()
}

// SetResults takes the scheduler's latest readings.
func (a *App) SetResults(results []sources.Result) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.results, a.updated = results, "updated "+a.Clock().Format("15:04:05")
}

// SetResult takes one source's newer reading in place of its old one (a press reads the command logs again before it decides).
func (a *App) SetResult(r sources.Result) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range a.results {
		if a.results[i].Name == r.Name {
			a.results[i] = r
		}
	}
}

// Model is the page for the latest readings, decided now.
func (a *App) Model() Page {
	a.mu.Lock()
	defer a.mu.Unlock()
	return Build(a.StartError, a.decide(a.Clock()), a.updated, a.Version, a.switches, a.Logins != nil)
}

// Offers are the buttons on offer from the latest readings, decided again now: the only ones a press runs.
func (a *App) Offers() map[string]words.Action {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.decide(a.Clock()).Offers()
}

// decide is the words of the latest readings; the caller holds mu.
func (a *App) decide(now time.Time) words.View {
	setup := a.Setup
	if a.Factory != nil {
		setup.Factory = a.Factory()
	}
	view := words.Decide(a.results, now, now.Sub(a.Origin).Seconds(), setup)
	view.History = words.HistoryFor(a.results, a.filter, now, setup)
	if a.Logins != nil {
		// Onto a list, never nil: no login warning and no other would be null, which the page cannot draw.
		logins := words.LoginWarnings(words.WithPodRefusals(a.Logins(), a.results, a.Setup, now), now)
		view.Warnings = append(append([]words.Warning{}, logins...), view.Warnings...)
	}
	return view
}

// PoolPods are the names of the pods the pool lists; not ok when the pool could not be read or a provider of it failed (its pods are
// then missing from the list, and a pod that is not listed is taken to be gone).
func (a *App) PoolPods() (names []string, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, r := range a.results {
		if pool, found := sources.Value[sources.Pool](r); found && r.Name == "pool" && len(pool.Failed) == 0 {
			for _, p := range pool.Pods {
				names = append(names, p.Name)
			}
			return names, true
		}
	}
	return nil, false
}

// SetHistoryFilter takes History's choice (an unknown one is All) and returns the page.
func (a *App) SetHistoryFilter(id string) Page {
	a.mu.Lock()
	a.filter = words.HistoryFilter(id)
	a.mu.Unlock()
	return a.Model()
}

// Refusal is why a button is not offered now, in plain words for the window.
func (a *App) Refusal(id string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return words.Refusal(id, a.results, a.Setup)
}

// Links are the addresses the page may open in the browser: the ones the model gives, and no other.
func (p Page) Links() map[string]bool {
	found := map[string]bool{}
	add := func(url string) {
		if url != "" {
			found[url] = true
		}
	}
	for _, w := range p.Warnings {
		add(w.Link)
	}
	for _, r := range p.Merges.Pulls.Rows {
		add(r.URL)
	}
	for _, r := range p.History.Rows {
		add(r.URL)
	}
	return found
}

// Busy is why an update must wait ("" when nothing is running), from the latest readings.
func (a *App) Busy() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return words.BusyWhy(a.results, a.Setup)
}

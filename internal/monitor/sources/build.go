package sources

import (
	"context"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/tailnet"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/project"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/results"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/settings"
)

// Project is one listed project and what its own checkout says of it.
type Project struct {
	settings.Project
	Facts project.Facts
}

// Deps are what every reading of the Monitor is made of: the settings, the network, the programs and the clock. The real ones are Real's; tests
// give recorded answers and fakes, so no test touches the network.
type Deps struct {
	Projects []Project
	Droplet  string // the CI box's name; "" reads no Droplet
	// Central is the central Droplet of this computer's box file (project.Central), nil on a computer with none.
	Central  *project.Box
	Limits   Limits
	Secrets  Secrets
	HTTP     *http.Client
	GitHub   string // GitHub's REST root unless a test sets it
	Tailnet  tailnet.Reader
	SSH      remote.Runner
	Pool     PoolDeps
	Logs     []LogDir // the folders of the buttons' command logs
	Alive    func(int) bool
	State    string // the Monitor's state folder, where the box's memory readings and the account's sessions are kept; "" keeps none
	Accounts string // the folder of the feed records, where the fomo-factory account's is; "" on a computer that keeps none
	Now      func() time.Time
	Wait     func(time.Duration) // between two asks of a provider that says "too often"
	// Store opens the project's log store; nil reads the real one through the project's own config. A project with no box settings has none.
	Store func(Project) Store
}

// Sources are every source of the Monitor with its pace, for the projects listed. Nothing is written anywhere.
func Sources(d Deps) []Scheduled {
	var all []Scheduled
	facts := map[string]project.Facts{}
	var box *project.Box
	for _, p := range d.Projects {
		facts[p.Name] = p.Facts
		if b := p.Facts.Box; b != nil && b.Name == d.Droplet && box == nil {
			box = b
		}
	}
	// With a box file every box's health comes over the broker, in the answer the reports source asks for.
	var health *BoxStore
	if c := d.Central; c != nil && c.Name == d.Droplet {
		box = centralOf(*c, d.Projects)
		health = NewBoxStore(c.ProductBoxes, d.State, d.Now)
	}
	pods := PodNamesOf(facts).With(d.Central)
	all = append(all, Scheduled{Source: ActivitySource(d.Logs, d.Alive, d.Now), Pace: ActivityPace})
	if box != nil {
		b := Box{Tailnet: d.Tailnet, SSH: d.SSH, Facts: *box}
		do := DigitalOceanFrom(d.Secrets, d.HTTP)
		all = append(all,
			Scheduled{Source: DropletSource(do, box.Name, d.Now), Every: dropletEvery},
			Scheduled{Source: DropletMergeSource(b, d.Now), Every: dropletSSHEvery},
			Scheduled{Source: DropletToolsSource(b), Every: dropletSSHEvery})
		if health == nil {
			all = append(all, Scheduled{Source: BoxMemorySource(b, d.Now, d.State), Every: dropletSSHEvery})
		} else {
			for _, name := range box.ProductBoxes {
				all = append(all, Scheduled{Source: ProductDropletSource(do, name, d.Now), Every: dropletEvery})
			}
		}
	}
	for _, p := range d.Projects {
		all = append(all, d.projectSources(p)...)
	}
	providers := ProviderDeps{HTTP: d.HTTP, Secrets: d.Secrets, Now: d.Now, Pods: pods}
	if d.Wait != nil {
		providers.Wait = func(_ context.Context, pause time.Duration) error { d.Wait(pause); return nil }
	}
	for _, name := range Providers {
		all = append(all, Scheduled{Source: MachinesSource(providers, name), Every: machinesEvery}, Scheduled{Source: BalanceSource(providers, name), Every: balanceEvery})
	}
	return append(all, Scheduled{Source: PoolSource(d.Pool), Every: poolEvery}, Scheduled{Source: ReportsSource(d.Pool, health), Every: reportsEvery},
		Scheduled{Source: AccountSource(d.Pool, d.Accounts, d.State, d.Now), Every: reportsEvery})
}

// centralOf is the central Droplet with each queue's listed project named.
func centralOf(central project.Box, listed []Project) *project.Box {
	queues := slices.Clone(central.Queues)
	for i := range queues {
		for _, p := range listed {
			if strings.EqualFold(p.Repository, queues[i].Repository) {
				queues[i].Project = p.Name
			}
		}
	}
	central.Queues = queues
	return &central
}

// projectSources are the readings of one project's repository and of its log store. A project's failure is its own: each source is its own
// goroutine and its own "can't tell".
func (d Deps) projectSources(p Project) []Scheduled {
	f := p.Facts
	g := NewGitHub(Repo{Project: p.Name, Repository: p.Repository, Landing: p.Landing != nil && *p.Landing, Owner: f.Owner, Target: f.Target, DraftMark: f.DraftMarker,
		Bots: results.Bots{Landing: f.LandingBot, Session: f.DevBot, Result: f.ResultMarker, Review: f.ReviewMarker}, Releases: f.Releases},
		GitHubDeps{Secrets: d.Secrets, HTTP: d.HTTP, BaseURL: d.GitHub, Now: d.Now})
	var scheduled func(time.Time) ([]results.Record, bool)
	var store Store
	if f.Box != nil && f.Box.CistoreConfig != "" {
		store = RealStore(filepath.Join(p.Checkout, filepath.FromSlash(f.Box.CistoreConfig)), d.Secrets)
		if d.Store != nil {
			store = d.Store(p)
		}
		scheduled = SpendRecords(store)
	}
	all := []Scheduled{
		{Source: PullRequestsSource(g), Every: time.Minute},
		{Source: MergedPullRequestsSource(g, d.Now), Every: time.Minute},
		{Source: SpendSource(g, d.Now, scheduled, d.Limits), Every: 5 * time.Minute},
	}
	if len(f.Releases) > 0 {
		all = append(all, Scheduled{Source: ReleasesSource(g), Every: releaseEvery})
	}
	if store != nil {
		all = append(all, Scheduled{Source: SweepsSource(p.Name, store), Every: 5 * time.Minute},
			Scheduled{Source: PodRecordsSource(p.Name, p.Repository, store, d.Now), Every: 5 * time.Minute})
	}
	return all
}

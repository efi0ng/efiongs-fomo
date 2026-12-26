// Package project reads what one project says of itself, from its own checkout: the branch it lands on, its two bots, the review
// marker, and the beginnings of the names of its pods (reviews, sessions, landings and those of a trial box). Each fact is read through
// the package that owns its table, so nothing is said twice and nothing here names a project. A project with no landing, or with no pods,
// is valid: what it does not say is left empty.
package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/landing/release"
	"github.com/efi0ng/efiongs-fomo/internal/planconf"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
	"github.com/efi0ng/efiongs-fomo/internal/review/config"
)

// Pod is a pod kind and the beginning of the names of its machines.
type Pod struct {
	Kind  string // "review", "session", "landing", or the same with "trial " before it
	Begin string
}

// Box is what a project's box settings say of its Droplet: its name and the places on it the Monitor reads. Paths are the box's own (Linux).
type Box struct {
	Name       string // the Droplet's name: its tailnet host name and its DigitalOcean tag
	LandedNote string // the daemon's note of the landing it runs (landing.json)
	ToolsFile  string // the daemon's note of the tooling it runs (tools.json)
	MemoryUnit string // the systemd unit whose journal holds the box's memory readings
	// CistoreConfig is the project's log store key names, a path in the project; the store's records (sweeps, pods) are read through it.
	CistoreConfig string
	// Queues are a central Droplet's, one for each product (Central); a box with them has no LandedNote.
	Queues []Queue
	// Pods are how the names of a central Droplet\'s pool pods begin (Central); a listed project\'s are in Facts.Pods.
	Pods []Pod
}

// Facts are what a project's checkout says. Empty where the project says nothing.
type Facts struct {
	Target       string         // the branch it lands on
	DraftMarker  string         // in the body of a draft submit's pull request
	DevBot       string         // the login sessions work as
	LandingBot   string         // the login the landing and the daemon work as
	ReviewMarker string         // the name in `<!-- name: {...} -->` of a review run's cost comment; with a landing only
	ResultMarker string         // the name of the landing's result comment marker; with a landing only
	SoakMarker   string         // the name of a soak run's cost marker; with a landing only
	Owner        string         // the login whose approval counts; with a landing only
	Releases     []release.Line // the project's release lines ([[daemon.release]]); with a landing only
	Box          *Box           // the Droplet the project's `[ci_box]` describes; nil with none
	Pods         []Pod          // in the order review, session, landing, then a trial box's
}

// Read reads the facts of the project whose checkout is root. withLanding is whether the project lands through the Factory: only then
// are the [landing] and [daemon] tables read (and required).
func Read(root string, withLanding bool) (Facts, error) {
	var f Facts
	var bots struct {
		Dev     string `toml:"dev_bot"`
		Landing string `toml:"landing_bot"`
		CIBox   *struct {
			Settings string `toml:"settings"`
		} `toml:"ci_box"`
	}
	file := filepath.Join(root, "factory.toml")
	if _, err := toml.DecodeFile(file, &bots); err != nil { // not strict: the file holds every tool's tables
		return Facts{}, fmt.Errorf("%s: %w", file, err)
	}
	f.DevBot, f.LandingBot = bots.Dev, bots.Landing
	if withLanding {
		facts, err := queue.LoadFacts(root)
		if err != nil {
			return Facts{}, err
		}
		f.Target, f.DraftMarker, f.ReviewMarker = facts.Target, facts.DraftMarker, facts.Markers.Review
		f.ResultMarker, f.SoakMarker, f.Owner, f.Releases = facts.Markers.Result, facts.Markers.Soak, facts.Owner, facts.Releases
		f.DevBot, f.LandingBot = facts.Markers.SessionBot, facts.Markers.LandingBot
	} else {
		plan, err := planconf.Load(root)
		if err != nil {
			return Facts{}, err
		}
		f.Target, f.DraftMarker = plan.Base, plan.PR.DraftMarker
		if err := readReviewSettings(root, &f); err != nil {
			return Facts{}, err
		}
	}
	if bots.CIBox != nil && bots.CIBox.Settings != "" {
		pods, box, err := readPods(root, bots.CIBox.Settings)
		if err != nil {
			return Facts{}, err
		}
		f.Pods, f.Box = pods, box
	}
	return f, nil
}

// readReviewSettings gives a project with no landing the review marker and the two logins of review.toml's [github] (session bot,
// then landing bot), where factory.toml left a bot empty. No file or no [github] says nothing. Only [github] is read: the file holds
// the review run's other tables.
func readReviewSettings(root string, f *Facts) error {
	file := filepath.Join(root, "review.toml")
	var s struct {
		GitHub config.GitHub `toml:"github"`
	}
	if _, err := toml.DecodeFile(file, &s); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("%s: %w", file, err)
	}
	f.ReviewMarker = s.GitHub.Marker
	if f.DevBot == "" && len(s.GitHub.Logins) > 0 {
		f.DevBot = s.GitHub.Logins[0]
	}
	if f.LandingBot == "" && len(s.GitHub.Logins) > 1 {
		f.LandingBot = s.GitHub.Logins[1]
	}
	return nil
}

// podsOf are the beginnings a pool's settings and a box's trials give, in the order review, session, landing, then the
// trials'.
func podsOf(p pool.Config, trial cibox.Trial) []Pod {
	pods := []Pod{{"review", p.Prefix}}
	if p.Dev != nil {
		pods = append(pods, Pod{"session", p.Dev.NamePrefix})
	}
	if p.Landing != nil {
		pods = append(pods, Pod{"landing", p.Landing.NamePrefix})
	}
	return append(pods, Pod{"trial review", trial.PodPrefix}, Pod{"trial session", trial.DevPrefix}, Pod{"trial landing", trial.LandingPrefix})
}

// readPods reads the box's settings file (its Droplet, its [trial] table and where the pool's file is) and the pool's file (its three
// beginnings).
func readPods(root, settings string) ([]Pod, *Box, error) {
	if !filepath.IsLocal(filepath.FromSlash(settings)) {
		return nil, nil, fmt.Errorf("%s: ci_box.settings is a path inside the project", filepath.Join(root, "factory.toml"))
	}
	file := filepath.Join(root, filepath.FromSlash(settings))
	text, err := os.ReadFile(file)
	if err != nil {
		return nil, nil, fmt.Errorf("the settings file %s cannot be read", file)
	}
	box, err := cibox.Parse(string(text), file)
	if err != nil {
		return nil, nil, err
	}
	poolFile := filepath.Join(root, filepath.FromSlash(box.Pool.Template))
	p, err := pool.LoadConfig(poolFile)
	if err != nil {
		return nil, nil, err
	}
	return podsOf(p, box.Trial), &Box{Name: box.Droplet.Name, LandedNote: path.Join(box.Folders.Home, landing.RequestName), ToolsFile: box.ToolsFile(), MemoryUnit: box.Services.Memory, CistoreConfig: box.PC.CistoreConfig}, nil
}

// Package project reads what one project says of itself, from its own checkout: the branch it lands on, its two bots, the review
// marker, and the beginnings of the names of its pods (reviews, sessions, landings and those of a trial box). Each fact is read through
// the package that owns its table, so nothing is said twice and nothing here names a project. A project with no landing, or with no pods,
// is valid: what it does not say is left empty.
package project

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
	"github.com/efi0ng/efiongs-fomo/internal/planconf"
	"github.com/efi0ng/efiongs-fomo/internal/pool"
)

// Pod is a pod kind and the beginning of the names of its machines.
type Pod struct {
	Kind  string // "review", "session", "landing", or the same with "trial " before it
	Begin string
}

// Facts are what a project's checkout says. Empty where the project says nothing.
type Facts struct {
	Target       string // the branch it lands on
	DevBot       string // the login sessions work as
	LandingBot   string // the login the landing and the daemon work as
	ReviewMarker string // the name in `<!-- name: {...} -->` of a review run's cost comment; with a landing only
	Pods         []Pod  // in the order review, session, landing, then a trial box's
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
		f.Target, f.ReviewMarker = facts.Target, facts.Markers.Review
		f.DevBot, f.LandingBot = facts.Markers.SessionBot, facts.Markers.LandingBot
	} else {
		plan, err := planconf.Load(root)
		if err != nil {
			return Facts{}, err
		}
		f.Target = plan.Base
	}
	if bots.CIBox != nil && bots.CIBox.Settings != "" {
		pods, err := readPods(root, bots.CIBox.Settings)
		if err != nil {
			return Facts{}, err
		}
		f.Pods = pods
	}
	return f, nil
}

// readPods reads the box's settings file (its [trial] table and where the pool's file is) and the pool's file (its three beginnings).
func readPods(root, settings string) ([]Pod, error) {
	if !filepath.IsLocal(filepath.FromSlash(settings)) {
		return nil, fmt.Errorf("%s: ci_box.settings is a path inside the project", filepath.Join(root, "factory.toml"))
	}
	file := filepath.Join(root, filepath.FromSlash(settings))
	text, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("the settings file %s cannot be read", file)
	}
	box, err := cibox.Parse(string(text), file)
	if err != nil {
		return nil, err
	}
	poolFile := filepath.Join(root, filepath.FromSlash(box.Pool.Template))
	p, err := pool.LoadConfig(poolFile)
	if err != nil {
		return nil, err
	}
	pods := []Pod{{"review", p.Prefix}}
	if p.Dev != nil {
		pods = append(pods, Pod{"session", p.Dev.NamePrefix})
	}
	if p.Landing != nil {
		pods = append(pods, Pod{"landing", p.Landing.NamePrefix})
	}
	return append(pods, Pod{"trial review", box.Trial.PodPrefix}, Pod{"trial session", box.Trial.DevPrefix}, Pod{"trial landing", box.Trial.LandingPrefix}), nil
}

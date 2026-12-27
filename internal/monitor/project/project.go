// Package project reads what one project says of itself, from its own checkout: the branch it lands on, its two bots and the review
// marker. Each fact is read through the package that owns its table, so nothing is said twice and nothing here names a project. A
// project with no landing is valid: what it does not say is left empty. What is said of boxes is in this computer's box file (Central).
package project

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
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

// Facts are what a project's checkout says. Empty where the project says nothing.
type Facts struct {
	Target       string         // the branch it lands on
	DraftMarker  string         // in the body of a draft submit's pull request
	DevBot       string         // the login sessions work as
	LandingBot   string         // the login the landing and the daemon work as
	ReviewMarker string         // the name in `<!-- name: {...} -->` of a review run's cost comment; with a landing only
	ResultMarker string         // the name of the landing's result comment marker; with a landing only
	Owner        string         // the login whose approval counts; with a landing only
	Releases     []release.Line // the project's release lines ([[daemon.release]]); with a landing only
	Pods         []Pod          // Read gives none: no project has pods of its own, the box file's pool's are Central's
}

// Read reads the facts of the project whose checkout is root. withLanding is whether the project lands through the Factory: only then
// are the [landing] and [daemon] tables read (and required).
func Read(root string, withLanding bool) (Facts, error) {
	var f Facts
	var bots struct {
		Dev     string `toml:"dev_bot"`
		Landing string `toml:"landing_bot"`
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
		f.ResultMarker, f.Owner, f.Releases = facts.Markers.Result, facts.Owner, facts.Releases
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

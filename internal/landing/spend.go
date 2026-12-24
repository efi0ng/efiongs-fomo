package landing

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

// Spend is the cap of a run. Its ceiling is read only from origin's target branch in the release copy, fetched just
// before the read: never the working tree, a local commit or a tag, since the same folder is a hand run's checkout. So no
// pull request, and no run by hand in a worktree, can raise its own cap; the target's protection (only approved
// merges and the landing bot move it) is what makes the figure owner-approved.
type Spend struct {
	e       Env
	target  string
	loaded  bool
	ceiling float64
	ref     string
	err     error // no approved figure could be read
}

// NewSpend is the cap for a run onto target.
func (e Env) NewSpend(target string) *Spend { return &Spend{e: e, target: target} }

func (s *Spend) read(ctx context.Context) {
	s.loaded = true
	s.ref = "origin/" + s.target
	remote := "refs/remotes/origin/" + s.target
	fresh, text := RefreshTarget(ctx, s.e.git, s.e.Release, s.target)
	if text != "" {
		s.e.Say(fmt.Sprintf("Could not fetch %s of the release copy before reading the spend ceiling: %s", s.target, strings.Join(strings.Fields(text), " ")))
	}
	if !fresh { // the cached ref may hold a ceiling since lowered: no approved figure is read from it
		s.err = stopped("No spend ceiling can be read from %s:factory.toml: origin could not be fetched and the ref held is older. The run has no approved cap; nothing was rented or run.", s.ref)
		return
	}
	code, text := s.e.git(ctx, s.e.Release, "show", remote+":factory.toml")
	var doc struct {
		Landing struct {
			Default *float64 `toml:"spend_default"`
			Ceiling *float64 `toml:"spend_ceiling"`
		} `toml:"landing"`
	}
	unread := code != 0 || toml.Unmarshal([]byte(text), &doc) != nil
	switch {
	case !unread && doc.Landing.Ceiling != nil:
		s.ceiling = *doc.Landing.Ceiling
	case !unread && doc.Landing.Default != nil: // the approved revision's default: no raise above it
		s.ceiling = *doc.Landing.Default
		s.e.Say(fmt.Sprintf("No spend ceiling can be read from %s:factory.toml; a cap above its default is not taken.", s.ref))
	default: // this checkout's own table is nobody's approval
		s.err = stopped("No spend ceiling can be read from %s:factory.toml, so the run has no approved cap. Nothing was rented or run.", s.ref)
	}
}

// Within is want, held to the approved ceiling; an error when there is none to read.
func (s *Spend) Within(ctx context.Context, want float64) (float64, error) {
	if !s.loaded {
		s.read(ctx)
	}
	if s.err != nil {
		return 0, s.err
	}
	return min(want, s.ceiling), nil
}

// Take is the cap for the setting text: empty is the default (never above the ceiling); a value that is not a
// number of dollars from the floor to the ceiling is not taken, and the run says so. With no approved ceiling to read it
// is an error: the run must not start.
func (s *Spend) Take(ctx context.Context, text string) (float64, error) {
	fallback, err := s.Within(ctx, s.e.Settings.SpendDefault)
	if err != nil {
		return 0, err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return fallback, nil
	}
	if v, err := strconv.ParseFloat(text, 64); spendNum.MatchString(text) && err == nil && SpendFloor <= v && v <= s.ceiling {
		return v, nil
	}
	s.e.Say(fmt.Sprintf("%s=%s is not a number of dollars from %.2f to %.2f; using %.2f.", s.e.Settings.SpendKey, text, SpendFloor, s.ceiling, fallback))
	return fallback, nil
}

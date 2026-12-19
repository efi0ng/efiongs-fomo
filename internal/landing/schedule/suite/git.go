package suite

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/quality"
)

// GitSource is Source over the daemon's clone of the project: it never clones (a clone is not done in 30 seconds and a
// killed one leaves a half clone: the host's provisioning makes it).
type GitSource struct {
	Work     string // the daemon's clone
	Target   string
	Settings *quality.Settings // the project's [quality] table: its known-flaky path and its merge titles
	Git      landing.Git       // the real git when nil
}

var _ Source = GitSource{}

func (g GitSource) git() landing.Git {
	if g.Git == nil {
		return landing.ExecGit
	}
	return g.Git
}

func (g GitSource) Head(ctx context.Context) (string, error) {
	if _, err := os.Stat(filepath.Join(g.Work, ".git")); err != nil {
		return "", fmt.Errorf("the daemon's clone %s is not made yet; the box's provisioning makes it", g.Work)
	}
	env := landing.Env{Git: g.git(), Settings: landing.Settings{Limits: landing.Limits{Git: 30}}}
	return env.FetchTarget(ctx, g.Work, g.Target)
}

func (g GitSource) KnownFlaky(ctx context.Context, ref string) ([]quality.Flaky, error) {
	return g.Settings.KnownFlakyAtCtx(ctx, g.Work, ref)
}

func (g GitSource) Merges(ctx context.Context, since, head string) ([]Merge, error) {
	code, text := g.git()(ctx, g.Work, "log", "--first-parent", "--min-parents=2", "--format=%P%x09%s", since+".."+head)
	if code != 0 {
		return nil, fmt.Errorf("git log %s..%s failed: %s", since[:min(7, len(since))], head[:min(7, len(head))], text)
	}
	var found []Merge
	for _, line := range strings.Split(text, "\n") {
		parents, subject, _ := strings.Cut(line, "\t")
		plan, run, ok := g.Settings.MatchTitle(subject)
		if fields := strings.Fields(parents); ok && len(fields) >= 2 {
			found = append(found, Merge{Plan: plan, RunID: run, BranchHead: fields[1]})
		}
	}
	return found, nil
}

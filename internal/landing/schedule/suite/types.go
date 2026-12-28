package suite

import (
	"context"

	"github.com/efi0ng/efiongs-fomo/internal/quality"
)

// Source is what the task reads of the project's git: the daemon's clone of it. Each call is made under the daemon's
// 30-second limit.
type Source interface {
	// Head is the target's head, fetched.
	Head(ctx context.Context) (string, error)
	// KnownFlaky is the known-flaky list as the commit ref has it.
	KnownFlaky(ctx context.Context, ref string) ([]quality.Flaky, error)
	// Merges are the landings merged into the target after since, up to head, newest first. An error is no landings.
	Merges(ctx context.Context, since, head string) ([]Merge, error)
}

// Merge is one landing the target's history names.
type Merge struct {
	Plan       string
	RunID      string // empty when the merge's title names none
	BranchHead string
}

// Issue is an open issue of the team: its identifier, its title and its text (description and comments).
type Issue struct {
	Identifier, Title, Text string
}

// Tracker is the issue tracker as the task files with it. What it files into (team, labels, status, priority) is its
// own. Each call is made under the daemon's 30-second limit.
type Tracker interface {
	// Open are the team's issues that are not done, canceled or duplicate.
	Open(ctx context.Context) ([]Issue, error)
	// Create files a new issue and gives its identifier.
	Create(ctx context.Context, title, text string) (string, error)
	Comment(ctx context.Context, identifier, text string) error
	// Relate says the issue is related to another, named by its identifier.
	Relate(ctx context.Context, identifier, other string) error
}

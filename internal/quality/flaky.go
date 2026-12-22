package quality

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/command"
)

// FlakyLifetime is how long an entry of the known-flaky list excuses a failure after its date.
const FlakyLifetime = 28

// Flaky is one entry of the known-flaky list: a test the owner accepted as unreliable.
type Flaky struct {
	Test       string `toml:"test"`
	Reason     string `toml:"reason"`
	ApprovedBy string `toml:"approved_by"`
	Date       string `toml:"date"`
	FollowUp   string `toml:"follow_up"`
}

// LastDay is the last day (YYYY-MM-DD) the entry excuses a failure: its date plus 28 days.
func (f Flaky) LastDay() (string, error) {
	day, err := time.Parse(time.DateOnly, f.Date)
	if err != nil {
		return "", fmt.Errorf("entry %q has a date that is not YYYY-MM-DD: %q", f.Test, f.Date)
	}
	return day.AddDate(0, 0, FlakyLifetime).Format(time.DateOnly), nil
}

// KnownFlakyAt is the known-flaky list as the commit ref has it, so a landing passes the merged tree and the merged
// commit's own list decides. A ref without the file has an empty list. An entry missing a field, or not signed
// approved_by = "owner", is refused by name.
func (s *Settings) KnownFlakyAt(root, ref string) ([]Flaky, error) {
	return s.KnownFlakyAtCtx(context.Background(), root, ref)
}

// KnownFlakyAtCtx is KnownFlakyAt with a limit: a git call that outlives ctx fails, and so does the read.
func (s *Settings) KnownFlakyAtCtx(ctx context.Context, root, ref string) ([]Flaky, error) {
	listed, err := gitText(ctx, root, "ls-tree", "--name-only", ref, "--", s.KnownFlaky)
	if err != nil {
		return nil, fmt.Errorf("could not read %s: %v", ref, err)
	}
	if strings.TrimSpace(listed) == "" {
		return nil, nil
	}
	text, err := gitText(ctx, root, "show", ref+":"+s.KnownFlaky)
	if err != nil {
		return nil, fmt.Errorf("could not read %s at %s: %v", s.KnownFlaky, ref, err)
	}
	return ParseKnownFlaky(text, ref+":"+s.KnownFlaky)
}

// ParseKnownFlaky reads the text of a known-flaky list; source names it in a refusal. An entry missing a field, or not
// signed approved_by = "owner", is refused by name.
func ParseKnownFlaky(text, source string) ([]Flaky, error) {
	var doc struct {
		Flaky []Flaky `toml:"flaky"`
	}
	if _, err := toml.Decode(text, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	for _, e := range doc.Flaky {
		var missing []string
		for _, f := range [][2]string{{"test", e.Test}, {"reason", e.Reason}, {"approved_by", e.ApprovedBy}, {"date", e.Date}, {"follow_up", e.FollowUp}} {
			if f[1] == "" {
				missing = append(missing, f[0])
			}
		}
		switch {
		case len(missing) > 0:
			return nil, fmt.Errorf("%s: entry %q needs %s", source, e.Test, strings.Join(missing, ", "))
		case e.ApprovedBy != "owner":
			return nil, fmt.Errorf("%s: entry %q needs approved_by = \"owner\"", source, e.Test)
		}
		if _, err := e.LastDay(); err != nil {
			return nil, fmt.Errorf("%s: %w", source, err)
		}
	}
	return doc.Flaky, nil
}

// LastDays maps each entry's test to its last day; a later entry for the same test replaces an earlier one.
func LastDays(entries []Flaky) map[string]string {
	days := make(map[string]string, len(entries))
	for _, e := range entries {
		days[e.Test], _ = e.LastDay()
	}
	return days
}

// gitText is a git command's output, trimmed; on failure the error carries git's own message.
func gitText(ctx context.Context, root string, args ...string) (string, error) {
	cmd := command.Context(ctx, "git", append([]string{"-C", root}, args...)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s", strings.TrimSpace(stdout.String()+stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

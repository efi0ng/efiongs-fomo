package words

import (
	"fmt"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/selfupdate"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/landingstage"
)

// toolsWords is what the Droplet's runner line adds about its tooling.
type toolsWords struct {
	Words string
	Amber bool
	Hover string
}

func text(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// ago is how long before now an ISO time was, in words; empty when it is not a time.
func ago(iso string, now time.Time) string {
	at, ok := landingstage.ParseTime(iso)
	if !ok {
		return ""
	}
	return DurationWords(max(0, now.Sub(at).Seconds())) + " ago"
}

func commitOf(record *selfupdate.Record) string {
	if record.Commit == "" {
		return "unknown"
	}
	return record.Commit[:min(7, len(record.Commit))]
}

func shortCommit(commit string) string { return commit[:min(7, len(commit))] }

func toolsHover(record *selfupdate.Record, now time.Time) string {
	lines := []string{"commit " + commitOf(record)}
	if when := ago(text(record.UpdatedAt), now); when != "" {
		lines = append(lines, "updated "+when)
	}
	if f := record.Failure; f != nil {
		back := ""
		if f.BackTo != nil && *f.BackTo != "" {
			back = ", went back to " + shortCommit(*f.BackTo)
		}
		when := strings.TrimRight(" "+ago(f.At, now), " ")
		lines = append(lines, fmt.Sprintf("update to %s failed%s%s", shortCommit(f.Commit), when, back))
	}
	return strings.Join(lines, "\n")
}

// toolsOf is the Droplet's tooling line, or nil while nothing is known to say (the question is not answered yet, or the Droplet
// is not on Tailscale). The Droplet's copy of the project follows the tip of its target branch, so the line names the commit.
func toolsOf(in Inputs, now time.Time) *toolsWords {
	r := in.DropletTools
	if r.Absent || r.Pending || (r.OK() && !r.V.Up) {
		return nil
	}
	record := r.V.Record
	if !r.OK() || record == nil {
		return &toolsWords{Words: "tools: can't tell"}
	}
	hover := toolsHover(record, now)
	switch {
	case text(record.UpdatingTo) != "":
		return &toolsWords{"updating to " + shortCommit(text(record.UpdatingTo)) + "…", true, hover}
	case record.Failure != nil:
		return &toolsWords{"tools " + commitOf(record) + " · " + shortCommit(record.Failure.Commit) + " failed", true, hover}
	}
	return &toolsWords{"tools " + commitOf(record), false, hover}
}

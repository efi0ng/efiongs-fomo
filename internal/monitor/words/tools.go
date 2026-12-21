package words

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing/selfupdate"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/landingstage"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

const behindAmber = 15 * time.Minute // a newer release this long out and the Droplet still on the old one is worth a look

// toolsWords is what the Droplet's runner line adds about its tooling.
type toolsWords struct {
	Words string
	Amber bool
	Hover string
}

var tagVersion = regexp.MustCompile(`v\d.*$`)

// shortTag is a release's tag without its line's prefix: "tools-v1.21.0" as "v1.21.0".
func shortTag(tag string) string {
	if v := tagVersion.FindString(tag); v != "" {
		return v
	}
	return tag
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

func toolsHover(record *selfupdate.Record, now time.Time) string {
	lines := []string{"commit " + commitOf(record)}
	if when := ago(text(record.UpdatedAt), now); when != "" {
		lines = append(lines, "updated "+when)
	}
	if f := record.Failure; f != nil {
		back := ""
		if f.BackTo != nil && *f.BackTo != "" {
			back = ", went back to " + shortTag(*f.BackTo)
		}
		when := strings.TrimRight(" "+ago(f.At, now), " ")
		lines = append(lines, fmt.Sprintf("update to %s failed%s%s", shortTag(f.Tag), when, back))
	}
	return strings.Join(lines, "\n")
}

// newestOut is the newest tag of the release line the Droplet's tag belongs to (the line whose prefix begins it, of the Droplet's own
// project when one is named) when it is newer than the Droplet's, with the time it was made. Another project that cannot be read
// hides nothing.
func newestOut(in Inputs, tag string) (newest string, at time.Time, found bool) {
	if !in.Releases.OK() && !(in.Releases.CantTell && len(in.Releases.V) > 0) {
		return "", time.Time{}, false
	}
	for _, p := range in.Releases.V {
		if in.BoxProject != "" && p.Project != in.BoxProject {
			continue
		}
		for _, line := range p.Lines {
			if strings.HasPrefix(tag, line.Prefix) && line.Tag != "" && sources.NewerTag(line.Tag, tag) {
				return line.Tag, line.At, true
			}
		}
	}
	return "", time.Time{}, false
}

// toolsOf is the Droplet's tooling line, or nil while nothing is known to say (the question is not answered yet, or the Droplet
// is not on Tailscale). The releases' readings know the newest release and when it was made.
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
	tag := text(record.Tag)
	switch {
	case text(record.UpdatingTo) != "":
		return &toolsWords{"updating to " + shortTag(text(record.UpdatingTo)) + "…", true, hover}
	case tag == "":
		return &toolsWords{"not a release · " + record.Commit[:min(7, len(record.Commit))], false, hover}
	}
	current := "tools " + shortTag(tag)
	if record.Failure != nil {
		return &toolsWords{current + " · " + shortTag(record.Failure.Tag) + " failed", true, hover}
	}
	if newest, at, out := newestOut(in, tag); out {
		return &toolsWords{current + " · " + shortTag(newest) + " out", !at.IsZero() && now.Sub(at) >= behindAmber, hover}
	}
	return &toolsWords{current, false, hover}
}

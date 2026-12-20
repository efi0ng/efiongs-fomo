package status

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/landing/selfupdate"
)

// readTools is the daemon's note of the tooling it runs (tools.json), or nil when there is none, it cannot be read or
// the call failed.
func readTools(ctx context.Context, d Deps, ip string) *selfupdate.Record {
	text, ok := d.ask(ctx, ip, "cat "+remote.Quote(d.Box.ToolsFile()), nil)
	if !ok {
		return nil
	}
	var rec selfupdate.Record
	if json.Unmarshal([]byte(text), &rec) != nil || rec == (selfupdate.Record{}) {
		return nil
	}
	return &rec
}

// ToolingLine is the tooling the box's daemon runs, in one line.
func ToolingLine(rec *selfupdate.Record) string {
	if rec == nil {
		return "tooling: not known (the daemon's tools.json could not be read)"
	}
	commit := firstRunes(rec.Commit, 7)
	var b strings.Builder
	if rec.Tag != nil && *rec.Tag != "" {
		fmt.Fprintf(&b, "tooling: %s (%s)", *rec.Tag, commit)
	} else {
		fmt.Fprintf(&b, "tooling: not a release (%s)", commit)
	}
	if text(rec.Package) != "" {
		fmt.Fprintf(&b, ", Factory package %s", *rec.Package)
	}
	if text(rec.UpdatingTo) != "" {
		fmt.Fprintf(&b, ", updating to %s", *rec.UpdatingTo)
	}
	if f := rec.Failure; f != nil {
		back := commit
		if f.BackTo != nil && *f.BackTo != "" {
			back = *f.BackTo
		}
		fmt.Fprintf(&b, "; update to %s failed at %s and went back to %s: %s", f.Tag, f.At, back, f.Reason)
	}
	if f := rec.PackageFailure; f != nil {
		fmt.Fprintf(&b, "; Factory package %s failed at %s: %s", f.Package, f.At, f.Reason)
	}
	return b.String()
}

func text(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func firstRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

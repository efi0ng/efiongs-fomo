package daemon

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/jobs"
)

const logPrefixName = "log-prefix"

// PlaceRefusals are the job commands of a project that write the log store in another place than its log_prefix: a
// project's jobs and its daemon must read and write one place. Its test kind and its schedules' kinds are looked at,
// in the job service's file cfg. A command of the landing program's `test` or `suite` with no --log-prefix writes at the
// root ("."); any other command is looked at only when it names a --log-prefix.
func PlaceRefusals(cfg jobs.Config, e Entry) []string {
	var kinds []string
	if e.JobKind != "" { // a caretaker entry has no test
		kinds = append(kinds, e.JobKind)
	}
	for _, sc := range e.Schedule {
		kinds = append(kinds, sc.Kind)
	}
	var out []string
	for _, kind := range kinds {
		k, ok := cfg.Kinds[kind]
		if !ok || len(k.Command) == 0 {
			continue
		}
		if place, named := jobPlace(k.Command); named && path.Clean(place) != path.Clean(e.LogPrefix) {
			out = append(out, fmt.Sprintf("project %s: job kind %s writes the log store at %q, not at its log_prefix %q", e.Repo, kind, place, e.LogPrefix))
		}
	}
	return out
}

// jobPlace is the place a command names with --log-prefix, the last one when it names several (as the flag parser reads
// it: one or two dashes, "=value" or the next word, nothing after a bare "--"); named is false for a command that says
// none and is not the landing program's own test or suite (which then write at the root).
func jobPlace(command []string) (place string, named bool) {
	for i := 0; i < len(command); i++ {
		word := command[i]
		if word == "--" {
			break
		}
		name, value, hasValue := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(word, "-"), "-"), "=")
		if !strings.HasPrefix(word, "-") || name != logPrefixName {
			continue
		}
		if !hasValue {
			if i+1 >= len(command) {
				continue
			}
			i++
			value = command[i]
		}
		place, named = value, true
	}
	if named {
		return place, true
	}
	if strings.TrimSuffix(filepath.Base(command[0]), ".exe") == "landing" {
		for _, word := range command[1:] {
			if word == "test" || word == "suite" {
				return ".", true
			}
		}
	}
	return "", false
}

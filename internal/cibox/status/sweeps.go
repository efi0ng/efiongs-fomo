package status

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

const (
	scan        = 30 // the newest records read for a schedule
	defaultDays = 1
)

// sweepLines are the lines for the daemon's schedules: when each last ran and when it is next due. The period is the
// box's own setting, as the daemon runs it, so with no box settings read no line claims one.
func (d Deps) sweepLines(ctx context.Context, ip string, say func(string, ...any)) {
	text, ok := d.ask(ctx, ip, ifExists(d.Box.SettingsFile()), nil)
	var settings map[string]string
	if ok {
		settings, _ = secretfile.Parse(text, d.Box.SettingsFile())
	}
	if settings == nil {
		say("sweeps: not shown, the box's settings could not be read")
		return
	}
	for key, days := range d.runningPeriods(ctx, ip) {
		settings[key] = days
	}
	var told, out []string
	for _, sweep := range d.Box.Sweeps {
		days, note := period(settings, sweep.Setting)
		if note != "" && !contains(told, note) {
			told = append(told, note)
		}
		out = append(out, d.sweepLine(ctx, sweep, days))
	}
	for _, line := range append(told, out...) {
		say("%s", line)
	}
}

// ifExists is the command that prints a file when it is there and nothing when it is not.
func ifExists(path string) string {
	q := remote.Quote(path)
	return fmt.Sprintf("if [ -e %s ]; then cat %s; fi", q, q)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// runningPeriods are the periods the daemon runs with, by setting name, from its own file on the box (a schedule the
// file lacks is off: 0): the settings file holds what the next set-up writes, not what the daemon runs with. None when
// there is no readable file.
func (d Deps) runningPeriods(ctx context.Context, ip string) map[string]string {
	text, ok := d.ask(ctx, ip, ifExists(d.Box.DaemonFile()), nil)
	if !ok || strings.TrimSpace(text) == "" {
		return nil
	}
	var host daemon.Host
	if _, err := toml.Decode(text, &host); err != nil {
		return nil
	}
	days := map[string]int{}
	for _, project := range host.Projects {
		for _, s := range project.Schedule {
			days[s.Name] = s.Days
		}
	}
	out := map[string]string{}
	for _, sweep := range d.Box.Sweeps {
		out[sweep.Setting] = fmt.Sprint(days[sweep.Name])
	}
	return out
}

// period is a setting's period in whole days (0 is off). A value that is not a whole number from 0 is the default, with
// a line saying so.
func period(settings map[string]string, key string) (days int, note string) {
	value, ok := settings[key]
	if !ok { // the box's file holds only what was set
		return defaultDays, ""
	}
	value = strings.TrimSpace(value)
	if n, ok := wholeDays(value); ok {
		return n, ""
	}
	return defaultDays, fmt.Sprintf("%s='%s' is not a whole number of days; using %d.", key, value, defaultDays)
}

// wholeDays is a number from ASCII digits only.
func wholeDays(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' || n > 1<<20 {
			return 0, false
		}
		n = n*10 + int(r-'0')
	}
	return n, true
}

func (d Deps) sweepLine(ctx context.Context, sweep cibox.Sweep, days int) string {
	if days == 0 {
		return sweep.Name + ": off"
	}
	records, err := d.Sweeps.Records(ctx, sweep.Name)
	if err != nil {
		return sweep.Name + ": can't tell"
	}
	return SweepLine(sweep, days, records, d.Now())
}

// SweepLine is `<name>: last <day> <result>, next due <day>` (`today` once the period has passed), `never run` or
// `running since <day>`. The last run is the newest record of any result; the period counts from the newest record
// that counts, and a day's one attempt holds, so a schedule is never due before the day after its newest record.
func SweepLine(sweep cibox.Sweep, days int, records []schedule.Record, now time.Time) string {
	var last time.Time
	var ok bool
	if len(records) > 0 {
		last, ok = schedule.StartedDay(records[0])
	}
	if !ok {
		return sweep.Name + ": never run"
	}
	if records[0].Str("result") == schedule.ResultRunning { // a run going on has no next due
		return fmt.Sprintf("%s: running since %s", sweep.Name, last.Format("2006-01-02"))
	}
	due := last.AddDate(0, 0, 1)
	for _, r := range records {
		if !schedule.Counts(r) {
			continue
		}
		if counted, ok := schedule.StartedDay(r); ok {
			due = later(due, counted.AddDate(0, 0, days))
		}
		break
	}
	today := now.UTC().Truncate(24 * time.Hour)
	when := due.Format("2006-01-02")
	if !due.After(today) {
		when = "today"
	}
	note := ""
	if sweep.Note != "" {
		note = " (" + sweep.Note + ")"
	}
	result := "?"
	if _, has := records[0]["result"]; has {
		result = records[0].Str("result")
	}
	if reason := records[0].Str("reason"); result == schedule.ResultRefused && reason != "" {
		result += " (" + reason + ")"
	}
	return fmt.Sprintf("%s: last %s %s, next due %s%s", sweep.Name, last.Format("2006-01-02"), result, when, note)
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

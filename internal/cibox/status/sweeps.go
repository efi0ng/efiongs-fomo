package status

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/landing/daemon"
	"github.com/efi0ng/efiongs-fomo/internal/landing/schedule"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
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
		days, note := cibox.Period(settings, sweep.Setting)
		if note != "" && !contains(told, note) {
			told = append(told, note)
		}
		out = append(out, d.sweepLine(ctx, sweep, ".", sweep.Name, days))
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

// productSweepLines are a central Droplet's: each product's schedules as the daemon noted them when it took them, with
// their periods, and the records below the product's place in the log store.
func (d Deps) productSweepLines(ctx context.Context, ip string, say func(string, ...any)) {
	for _, p := range d.Box.Central.Products {
		var schedules []daemon.Schedule
		text, ok := d.ask(ctx, ip, ifExists(path.Join(d.Box.ProductFolders(p).Queue, daemon.SchedulesNote)), nil)
		if !ok || json.Unmarshal([]byte(text), &schedules) != nil {
			say("sweeps (%s): not known (the daemon's note of them cannot be read)", p.Repo)
			continue
		}
		for _, s := range schedules {
			sweep := cibox.Sweep{Name: s.Name + " (" + p.Repo + ")"}
			if s.Task == daemon.TaskSuite {
				sweep.Note = "when the target moves"
			}
			if setting := daemon.PeriodSetting(s.Task); setting != "" && s.Days == 0 {
				say("%s: off (to run it, give %s its days: `%s settings set %s=N`)", sweep.Name, setting, d.CommandName, setting)
				continue
			}
			say("%s", d.sweepLine(ctx, sweep, p.LogPrefix, s.Name, s.Days))
		}
	}
}

// sweepLine is the line of a schedule, named as sweep is, whose records are the folder name below place.
func (d Deps) sweepLine(ctx context.Context, sweep cibox.Sweep, place, name string, days int) string {
	if days == 0 {
		return sweep.Name + ": off"
	}
	records, err := d.Sweeps.Records(ctx, place, name)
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

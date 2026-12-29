package queue

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/release"
	"github.com/efi0ng/efiongs-fomo/internal/linear"
	"github.com/efi0ng/efiongs-fomo/internal/planconf"
)

// Daemon is the [daemon] table of a project's factory.toml: the facts the landing daemon needs that no other table
// holds. Every key is required, and an unknown key or a missing one is refused by name. A project that does not run
// the daemon has no such table, and the other tools still load its file.
type Daemon struct {
	// Owner is the login whose approval and labels count.
	Owner string `toml:"owner"`
	// AcceptLabel is the label with which the owner lets a run go on when only known-flaky tests fail.
	AcceptLabel string `toml:"accept_label"`
	// The names of the hidden markers in the landing's comments (`<!-- name: {...} -->`): a landing result and a
	// review run's cost.
	ResultMarker string `toml:"result_marker"`
	ReviewMarker string `toml:"review_marker"`
	// HeadResultMarker is the name of the hidden trailer (`<!-- name: JOB -->`) that ends a result comment and makes its post
	// idempotent: a restart finds the comment already there.
	HeadResultMarker string `toml:"head_result_marker"`
	// SessionBot is the login of the App a session works as: it may post a review run's cost marker.
	SessionBot string `toml:"session_bot"`
	// Release are the project's release lines (none is allowed): [[daemon.release]], each with name, prefix, changes,
	// changelog, touched_by and when.
	Release []release.Line `toml:"release"`
	// Suite is how the scheduled full suite is filed when it is red; absent for a project that schedules none.
	Suite *Suite `toml:"suite"`
	// Check are the project's own scheduled checks: [[daemon.check]], none is allowed.
	Check []Check `toml:"check"`
	// Caretaker is [[daemon.caretaker]]: how the scheduled map caretaker files its issues; none for a project that
	// schedules none. Until projects define caretakers, the one entry is named "map".
	Caretaker []Caretaker `toml:"caretaker"`
}

// Suite is the [daemon.suite] table: the UTC hour from which the day's run may start, the labels and the priority of the
// issue a red run files. Labels may be none: a project with no label files by its team alone.
type Suite struct {
	Hour     int      `toml:"hour"`
	Labels   []string `toml:"labels"`
	Priority string   `toml:"priority"`
}

// decodeDaemon reads the [daemon] table of folder's factory.toml and refuses an unknown key; other tools' tables are
// ignored. file is the path a refusal names.
func decodeDaemon(folder string) (table Daemon, md toml.MetaData, file string, err error) {
	file = filepath.Join(folder, "factory.toml")
	var doc struct {
		Daemon *Daemon `toml:"daemon"`
	}
	if md, err = toml.DecodeFile(file, &doc); err != nil {
		return Daemon{}, md, file, fmt.Errorf("%s: %w", file, err)
	}
	if doc.Daemon == nil {
		return Daemon{}, md, file, fmt.Errorf("%s has no [daemon] table", file)
	}
	for _, k := range md.Undecoded() {
		// soak_marker is read by nothing, but a release from before 2026-12-26 refuses a file without it, so files keep it.
		if len(k) > 0 && k[0] == "daemon" && k.String() != "daemon.soak_marker" {
			return Daemon{}, md, file, fmt.Errorf("%s: [daemon] has an unknown key %s", file, k)
		}
	}
	return *doc.Daemon, md, file, nil
}

// audit is the settings of the one caretaker, nil with none.
func (d Daemon) audit() *Audit {
	if len(d.Caretaker) != 1 {
		return nil
	}
	return &d.Caretaker[0].Audit
}

// LoadDaemon reads and checks the [daemon] table of folder's factory.toml; other tools' tables are ignored.
func LoadDaemon(folder string) (Daemon, error) {
	table, md, file, err := decodeDaemon(folder)
	if err != nil {
		return Daemon{}, err
	}
	typ, value := reflect.TypeOf(Daemon{}), reflect.ValueOf(table)
	for i := 0; i < typ.NumField(); i++ {
		key, _, _ := strings.Cut(typ.Field(i).Tag.Get("toml"), ",")
		if typ.Field(i).Type.Kind() != reflect.String {
			continue // the release lines are optional
		}
		if !md.IsDefined("daemon", key) {
			return Daemon{}, fmt.Errorf("%s: [daemon] %s is missing", file, key)
		}
		if strings.TrimSpace(value.Field(i).String()) == "" {
			return Daemon{}, fmt.Errorf("%s: [daemon] %s is empty", file, key)
		}
	}
	if err := release.ValidateLines(table.Release); err != nil {
		return Daemon{}, fmt.Errorf("%s: %w", file, err)
	}
	if err := checkSuite(file, md, table.Suite); err != nil {
		return Daemon{}, err
	}
	if err := checkChecks(file, table.Check); err != nil {
		return Daemon{}, err
	}
	if err := checkCaretakers(file, folder, md, table.Caretaker); err != nil {
		return Daemon{}, err
	}
	return table, nil
}

// Facts are what the queue needs to know of a project, each read from the table that owns it: the target branch and
// the draft marker from [plan] (base, pr.draft_marker), the landing bot from [landing] (bot_login), the rest from
// [daemon].
type Facts struct {
	Target      string
	DraftMarker string
	Owner       string
	AcceptLabel string
	Markers     Markers
	Releases    []release.Line
	Suite       *Suite
	Checks      []Check
	Audit       *Audit
}

// LoadFacts reads the project's facts from the factory.toml of folder.
func LoadFacts(folder string) (Facts, error) {
	plan, err := planconf.Load(folder)
	if err != nil {
		return Facts{}, err
	}
	settings, err := landing.Load(folder)
	if err != nil {
		return Facts{}, err
	}
	daemon, err := LoadDaemon(folder)
	if err != nil {
		return Facts{}, err
	}
	return Facts{Target: plan.Base, DraftMarker: plan.PR.DraftMarker, Owner: daemon.Owner, AcceptLabel: daemon.AcceptLabel,
		Markers: Markers{Result: daemon.ResultMarker, Review: daemon.ReviewMarker, HeadResult: daemon.HeadResultMarker,
			LandingBot: settings.BotLogin, SessionBot: daemon.SessionBot}, Releases: daemon.Release, Suite: daemon.Suite, Checks: daemon.Check, Audit: daemon.audit()}, nil
}

// checkSuite refuses a [daemon.suite] table with its hour or priority left out or out of range: the daemon would
// otherwise find out when a red run is filed.
func checkSuite(file string, md toml.MetaData, s *Suite) error {
	if s == nil {
		return nil
	}
	for _, key := range []string{"hour", "priority"} {
		if !md.IsDefined("daemon", "suite", key) {
			return fmt.Errorf("%s: [daemon.suite] %s is missing", file, key)
		}
	}
	if s.Hour < 0 || s.Hour > 23 {
		return fmt.Errorf("%s: [daemon.suite] hour is %d, a UTC hour from 0 to 23", file, s.Hour)
	}
	if !linear.ValidPriority(s.Priority) {
		return fmt.Errorf("%s: [daemon.suite] priority %q is not one of Linear's (none, urgent, high, medium, low)", file, s.Priority)
	}
	return nil
}

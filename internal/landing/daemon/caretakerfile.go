package daemon

import (
	"fmt"
	"path"
	"reflect"
	"strings"
)

// CaretakerEntry is one [[caretaker]] of a daemon's file: a repository whose map caretaker the daemon runs and whose
// caretaker pull requests it approves, with no landing queue, no box and no test job. Every key is required.
type CaretakerEntry struct {
	Repo      string `toml:"repo"`       // owner/name
	Checkout  string `toml:"checkout"`   // the copy that follows the target: its factory.toml holds the repository's facts
	Dir       string `toml:"dir"`        // the job's folder: the run's answer and the synced records
	Work      string `toml:"work"`       // the daemon's clone
	LogPrefix string `toml:"log_prefix"` // its place in the log store
	ClientID  string `toml:"client_id"`  // the landing App's client id
	KeyFile   string `toml:"key_file"`   // the path of the App's private key
	Kind      string `toml:"kind"`       // the job service's kind of the caretaker's job
	Days      int    `toml:"days"`       // the period; 0 turns it off
}

// Name is the repository's name without its owner: what ends the titles of its issues.
func (c CaretakerEntry) Name() string { return path.Base(c.Repo) }

// Entry is the caretaker entry in the shape the scheduler's task and the checks of places take: its one schedule, and no
// test job or box.
func (c CaretakerEntry) Entry() Entry {
	return Entry{Repo: c.Repo, Checkout: c.Checkout, Dir: c.Dir, Work: c.Work, LogPrefix: c.LogPrefix, ClientID: c.ClientID, KeyFile: c.KeyFile,
		Schedule: []Schedule{{Name: TaskAudit, Kind: c.Kind, Days: c.Days, Task: TaskAudit}}}
}

// checkCaretakerEntries refuses a [[caretaker]] with a key missing, empty or unusable; raw are the tables as the file
// wrote them, so a days of 0 is told from a days left out.
func checkCaretakerEntries(entries []CaretakerEntry, raw []map[string]any, haveStore bool) error {
	typ := reflect.TypeOf(CaretakerEntry{})
	for n, c := range entries {
		refuse := func(format string, args ...any) error {
			return fmt.Errorf("[[caretaker]] %d (%s): %s", n+1, c.Repo, fmt.Sprintf(format, args...))
		}
		for i := 0; i < typ.NumField(); i++ {
			key := tomlKey(typ.Field(i))
			if _, ok := raw[n][key]; !ok {
				return refuse("%s is missing", key)
			}
			if value := reflect.ValueOf(c).Field(i); value.Kind() == reflect.String && strings.TrimSpace(value.String()) == "" {
				return refuse("%s is empty", key)
			}
		}
		switch {
		case !nameRe.MatchString(c.Kind) || len(c.Kind) > maxKind:
			return refuse("kind %q is lower-case letters, digits and - (at most %d), starting with a letter", c.Kind, maxKind)
		case c.Days < 0:
			return refuse("days is %d, a whole number of days from 0", c.Days)
		case !haveStore:
			return refuse("needs the daemon's [logstore]: the caretaker's records are kept there")
		}
	}
	return nil
}

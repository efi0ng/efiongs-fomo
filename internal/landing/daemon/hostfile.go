package daemon

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/jobs"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

// A daemon's file lists the projects the daemon serves and, for each, what the host decides: its folders, its GitHub
// App (the client id and the path of the key file, never a key), its test job kind and its place in the log store.
// What the project itself says (target, markers, owner, release lines) is in its own factory.toml.

// Entry is one project of a daemon's file. Every key but schedule and periods is required.
type Entry struct {
	Repo      string `toml:"repo"`       // owner/name
	Checkout  string `toml:"checkout"`   // the installed release: its factory.toml holds the project's facts
	Dir       string `toml:"dir"`        // the job's folder: landing.json, the settling receipts
	Work      string `toml:"work"`       // the daemon's clone, where it pushes from
	JobKind   string `toml:"job_kind"`   // the job service's kind of this project's test
	LogPrefix string `toml:"log_prefix"` // its place in the log store
	ClientID  string `toml:"client_id"`  // the App's client id
	KeyFile   string `toml:"key_file"`   // the path of the App's private key
	// Box is the product box whose job service runs this project's test, reached over the broker on the box's subjects.
	Box string `toml:"box"`
	// Schedule is the project's timed jobs; none means nothing runs. A project with one needs the daemon's [logstore].
	Schedule []Schedule `toml:"schedule"`
	// Periods are the periods, in days, of the schedules a product box's project takes from its own factory.toml, by
	// setting name (productschedules.go).
	Periods map[string]int `toml:"periods,omitempty"`
}

// TaskSuite is the task of the scheduled full suite.
const TaskSuite = "suite"

// TaskAudit is the task of the scheduled map caretaker.
const TaskAudit = "map-caretaker"

// TaskCheck is the start of the task of a project's own scheduled check: "check:" and the name of its [[daemon.check]].
const TaskCheck = "check:"

// CheckName is the name of the check a task names, and whether it names one.
func CheckName(task string) (name string, ok bool) { return strings.CutPrefix(task, TaskCheck) }

// SweepRecords is the folder, below a project's job folder, where the schedules' records are synced to.
const SweepRecords = "sweep-records"

// Reserved are the names the daemon's own job folder already uses (a check may not take one): the suite's answer, the
// job clones (a check's folder is cleared when it starts), the settling receipts, the synced records and the request's file. A check named x also keeps x-filed.json there.
func Reserved() []string {
	return []string{landing.SuiteFolder, landing.AuditFolder, landing.SuiteCloneName, landing.CloneName, SettlingName, SweepRecords, strings.TrimSuffix(landing.RequestName, ".json")}
}

// Schedule is one timed job of a project: a record name, the job service's kind it starts and how often, in whole days
// (0 is off). Every key is required. The job's id is the kind and the UTC day, so a kind belongs to one project.
type Schedule struct {
	Name string `toml:"name"` // the folder of its records below the project's place in the log store: lower-case letters, digits and -
	Kind string `toml:"kind"` // the job service's kind of this run
	Days int    `toml:"days"` // the period; 0 turns it off
	// Task is optional: "map-caretaker" is the scheduled map caretaker (it needs [[daemon.caretaker]] and the job kind running the audit).
	// "suite" is the Factory's scheduled full suite on the project's target, whose red is filed as an issue
	// (it needs [daemon.suite] in the project's factory.toml and the job kind running `landing suite`). Empty: the job is plain.
	Task string `toml:"task"`
}

// Service is where the daemon's job service client and its settings are.
type Service struct {
	Runner      string `toml:"runner"`
	Config      string `toml:"config"`
	Credentials string `toml:"credentials"`
}

// LogStore is the log store's program as the daemon runs it: where a release note is put. It is optional: without it a
// release request is still served, and the note is said to be unwritten.
type LogStore struct {
	Program string   `toml:"program"`
	Config  string   `toml:"config"`
	Secrets []string `toml:"secrets"`
}

// Update is how the daemon updates itself; without the table it does not. Every key but release is required.
type Update struct {
	Program string   `toml:"program"` // the start path: the program the service manager starts, replaced by a copy the daemon's user can write
	Setup   []string `toml:"setup"`   // the set-up command and its arguments, run as the daemon's user
	Tools   []string `toml:"tools"`   // the tools besides landing whose pinned programs must be in the cache
	// Release is the folder that holds the Factory's release, where its install runs: the projects' copies are only read,
	// so nothing in them is ever run.
	Release string `toml:"release"`
}

// Host is one daemon's file.
type Host struct {
	// Dir is the daemon's own folder: a `daemon.stop` in it stops every project.
	Dir      string    `toml:"dir"`
	Service  Service   `toml:"jobs"`
	LogStore *LogStore `toml:"logstore"`
	Update   *Update   `toml:"update"`
	// Reviews is the daemon's review desk; without the table it answers no review.
	Reviews  *Reviews `toml:"reviews"`
	Projects []Entry  `toml:"project"`
	// Caretakers are the repositories with a map caretaker and no landing queue.
	Caretakers []CaretakerEntry `toml:"caretaker,omitempty"`
}

// File is a daemon's file as read: its path, the daemon's name (the file's name without .toml) and its content.
type File struct {
	Path string
	Name string
	Host Host
}

// StopName is the file in the daemon's folder that asks it to stop.
const StopName = "daemon.stop"

// LoadFile reads and checks a daemon's file: an unknown key and a missing or empty one are refused by name.
func LoadFile(path string) (File, error) {
	var host Host
	md, err := toml.DecodeFile(path, &host)
	if err != nil {
		return File{}, fmt.Errorf("%s: %w", path, err)
	}
	var raw struct {
		Project   []map[string]any `toml:"project"`
		Caretaker []map[string]any `toml:"caretaker"`
		Reviews   struct {
			Repo []map[string]any `toml:"repo"`
		} `toml:"reviews"`
	}
	if _, err := toml.DecodeFile(path, &raw); err != nil {
		return File{}, fmt.Errorf("%s: %w", path, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		return File{}, fmt.Errorf("%s has an unknown key %s", path, undecoded[0])
	}
	for _, k := range []struct {
		table string
		typ   reflect.Type
		value reflect.Value
	}{{"jobs", reflect.TypeOf(Service{}), reflect.ValueOf(host.Service)}} {
		for i := 0; i < k.typ.NumField(); i++ {
			key := tomlKey(k.typ.Field(i))
			if !md.IsDefined(k.table, key) {
				return File{}, fmt.Errorf("%s: [%s] %s is missing", path, k.table, key)
			}
			if strings.TrimSpace(k.value.Field(i).String()) == "" {
				return File{}, fmt.Errorf("%s: [%s] %s is empty", path, k.table, key)
			}
		}
	}
	if s := host.LogStore; s != nil && (strings.TrimSpace(s.Program) == "" || strings.TrimSpace(s.Config) == "") {
		return File{}, fmt.Errorf("%s: [logstore] needs program and config", path)
	}
	if u := host.Update; u != nil {
		for _, k := range []string{"program", "setup", "tools", "release"} {
			if !md.IsDefined("update", k) {
				return File{}, fmt.Errorf("%s: [update] %s is missing", path, k)
			}
		}
		if strings.TrimSpace(u.Release) == "" {
			return File{}, fmt.Errorf("%s: [update] release is empty", path)
		}
		if strings.TrimSpace(u.Program) == "" || len(u.Setup) == 0 || strings.TrimSpace(u.Setup[0]) == "" {
			return File{}, fmt.Errorf("%s: [update] program and setup must not be empty", path)
		}
	}
	if strings.TrimSpace(host.Dir) == "" {
		return File{}, fmt.Errorf("%s: dir is missing or empty", path)
	}
	if len(host.Projects) == 0 && len(host.Caretakers) == 0 {
		return File{}, fmt.Errorf("%s lists no [[project]] and no [[caretaker]]", path)
	}
	typ := reflect.TypeOf(Entry{})
	for n, entry := range host.Projects {
		for i := 0; i < typ.NumField(); i++ {
			if typ.Field(i).Type.Kind() != reflect.String || typ.Field(i).Tag.Get("optional") == "true" {
				continue
			}
			key := tomlKey(typ.Field(i))
			if _, ok := raw.Project[n][key]; !ok {
				return File{}, fmt.Errorf("%s: [[project]] %d (%s): %s is missing", path, n+1, entry.Repo, key)
			}
			if strings.TrimSpace(reflect.ValueOf(entry).Field(i).String()) == "" {
				return File{}, fmt.Errorf("%s: [[project]] %d (%s): %s is empty", path, n+1, entry.Repo, key)
			}
		}
	}
	if err := checkReviews(host.Reviews); err != nil {
		return File{}, fmt.Errorf("%s: %w", path, err)
	}
	for n, repo := range raw.Reviews.Repo {
		for key, value := range repo { // every spelling: the decoder takes Model_Key_Secret for model_key_secret
			if v, ok := value.(string); ok && strings.EqualFold(key, "model_key_secret") && strings.TrimSpace(v) == "" {
				return File{}, fmt.Errorf("%s: [[reviews.repo]] %d (%v): model_key_secret is empty", path, n+1, repo["name"])
			}
		}
	}
	if host.Reviews != nil && host.LogStore == nil {
		return File{}, fmt.Errorf("%s: [reviews] needs the daemon's [logstore]: the review jobs' records are kept there", path)
	}
	for n, entry := range host.Projects {
		if err := checkBox(entry, host.LogStore != nil); err != nil {
			return File{}, fmt.Errorf("%s: [[project]] %d (%s): %w", path, n+1, entry.Repo, err)
		}
		if err := checkSchedules(entry, raw.Project[n]["schedule"]); err != nil {
			return File{}, fmt.Errorf("%s: [[project]] %d (%s): %w", path, n+1, entry.Repo, err)
		}
	}
	if err := checkCaretakerEntries(host.Caretakers, raw.Caretaker, host.LogStore != nil); err != nil {
		return File{}, fmt.Errorf("%s: %w", path, err)
	}
	return File{Path: path, Name: strings.TrimSuffix(filepath.Base(path), ".toml"), Host: host}, nil
}

// checkBox refuses a box key that names no box, and a box with no log store to read its jobs' records from.
func checkBox(entry Entry, haveStore bool) error {
	switch {
	case !jobs.ValidBox(entry.Box):
		return fmt.Errorf("box %q is not a host name (lower-case letters, digits and -)", entry.Box)
	case !haveStore:
		return fmt.Errorf("box needs the daemon's [logstore]: the box's test records are read from there")
	}
	return nil
}

var nameRe = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// maxKind keeps kind + "-" + the day within the 64 characters a job id may have.
const maxKind = 55

// checkSchedules refuses a schedule with a key missing, a name or kind that cannot be used, or one used twice; raw is
// the table as the file wrote it, so a days of 0 is told from a days left out.
func checkSchedules(entry Entry, raw any) error {
	if len(entry.Schedule) == 0 {
		return nil
	}
	tables, _ := raw.([]map[string]any)
	names, kinds := map[string]bool{}, map[string]bool{}
	suites, audits, checks := false, false, map[string]bool{}
	for i, sc := range entry.Schedule {
		for _, key := range []string{"name", "kind", "days"} {
			if _, ok := tables[i][key]; !ok {
				return fmt.Errorf("[[project.schedule]] %d: %s is missing", i+1, key)
			}
		}
		switch {
		case !nameRe.MatchString(sc.Name):
			return fmt.Errorf("[[project.schedule]] %d: name %q is lower-case letters, digits and -, starting with a letter", i+1, sc.Name)
		case !nameRe.MatchString(sc.Kind) || len(sc.Kind) > maxKind:
			return fmt.Errorf("[[project.schedule]] %d: kind %q is lower-case letters, digits and - (at most %d), starting with a letter", i+1, sc.Kind, maxKind)
		case sc.Task != "" && sc.Task != TaskSuite && sc.Task != TaskAudit && !validCheckTask(sc.Task):
			return fmt.Errorf("[[project.schedule]] %d (%s): task %q is not one the daemon has (%s, %s, or %s<name of a [[daemon.check]]>)", i+1, sc.Name, sc.Task, TaskSuite, TaskAudit, TaskCheck)
		case checks[sc.Task]:
			return fmt.Errorf("[[project.schedule]] %d (%s): the task %s is used twice", i+1, sc.Name, sc.Task)
		case sc.Task == TaskSuite && suites:
			return fmt.Errorf("[[project.schedule]] %d (%s): the suite task is used twice", i+1, sc.Name)
		case sc.Task == TaskAudit && audits:
			return fmt.Errorf("[[project.schedule]] %d (%s): the map-caretaker task is used twice", i+1, sc.Name)
		case sc.Days < 0:
			return fmt.Errorf("[[project.schedule]] %d (%s): days is %d, a whole number of days from 0", i+1, sc.Name, sc.Days)
		case names[sc.Name]:
			return fmt.Errorf("schedule name %s is listed twice", sc.Name)
		case kinds[sc.Kind]:
			return fmt.Errorf("schedule job kind %s is listed twice", sc.Kind)
		}
		names[sc.Name], kinds[sc.Kind] = true, true
		suites, audits = suites || sc.Task == TaskSuite, audits || sc.Task == TaskAudit
		if _, ok := CheckName(sc.Task); ok {
			checks[sc.Task] = true
		}
	}
	return nil
}

func validCheckTask(task string) bool {
	name, ok := CheckName(task)
	return ok && nameRe.MatchString(name)
}

func tomlKey(f reflect.StructField) string {
	key, _, _ := strings.Cut(f.Tag.Get("toml"), ",")
	return key
}

// LoadFolder reads every daemon file (`*.toml`) in the host's folder of them, in name order.
func LoadFolder(folder string) ([]File, error) {
	names, err := filepath.Glob(filepath.Join(folder, "*.toml"))
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	var files []File
	for _, name := range names {
		if info, err := os.Stat(name); err != nil || !info.Mode().IsRegular() {
			continue
		}
		file, err := LoadFile(name)
		if err != nil {
			return nil, err
		}
		files = append(files, file)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("%s holds no daemon file (*.toml)", folder)
	}
	return files, nil
}

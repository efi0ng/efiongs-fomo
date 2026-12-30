package sources

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
)

// A button's command runs apart from the window, its output in one log under a monitor's logs folder, one file per run, so it
// carries on if the window closes and the next window shows how it went. Go's own logs and the ones the Python `detached` wrapper
// writes have the same format, and both folders are read, so a window never offers what a command in either is running.
const (
	keepLogs    = 20               // the newest logs looked at whatever their age
	startingFor = 20 * time.Second // a log with no pid line yet is a command just started, for this long
	headerMark  = "# {"
	pidMark     = "# pid "
	exitMark    = "# exit "

	// UnreadableID is the id of a command whose log cannot be read while it may still run: it blocks every conflicting action.
	UnreadableID = "unreadable"
)

// MayRunFor is how long after its last line a log may still be a running command's: the longest limit of a button's command
// and a minute for the wrapper to end it. A younger log is never pruned or left unread, however many are newer.
const MayRunFor = 3*time.Hour + time.Minute

// Activity is one command's log read: its title, whether it still runs, how it ended.
type Activity struct {
	Log            string // the log file's name
	Action         string // the id of the action that started it
	Title          string
	Running        bool
	ExitCode       *int // nil: no exit line (still running, or it ended without saying how)
	Pid            *int // the command's wrapper
	Age            time.Duration
	LastLine       string // the last line the command printed, not a "# " line of the wrapper
	LastJSON       string // the last line that is one JSON object: a command that prints its result as JSON may print a stderr line after it
	Found          bool   // false: there is no log
	Previous       *Activity
	RunningActions []string // every command still running in any folder asked, not only the newest: a Stop's log must not hide a Start's
	OnProducts     bool     // the command said the central Droplet is ready and it is on the product boxes (a Start)
	// StartOnProducts is whether a Start that still runs has said so, in any folder asked.
	StartOnProducts bool
	// Ended are the commands that have ended, in any folder asked, oldest first in each: the newest one of a box says whether it was just stopped.
	Ended []Ended
	// Since is how long ago the newest command of the own folder started; a command that ended more lately ended after it.
	Since time.Duration
}

// Ended is a command that runs no more: what it was, whether it ended with exit 0, how long ago, and its log's name.
type Ended struct {
	Action     string
	Well       bool
	Age        time.Duration
	Log        string
	OnProducts bool // it said it was on the product boxes (a Start)
}

// ParseLog is an Activity from a log's text; alive says whether the wrapper's pid still runs, age how old the file is.
func ParseLog(text string, alive func(int) bool, age time.Duration) (Activity, error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	a := Activity{Found: true, Age: age}
	if strings.HasPrefix(lines[0], headerMark) {
		var raw map[string]any
		if err := json.Unmarshal([]byte(lines[0][2:]), &raw); err != nil { // half written: whose command it is is unknown, whether it runs is not
			raw = map[string]any{"action": UnreadableID}
		}
		a.Action, _ = raw["action"].(string)
		a.Title, _ = raw["title"].(string)
	}
	for _, line := range lines {
		if rest, ok := strings.CutPrefix(line, pidMark); ok && a.Pid == nil {
			n, err := strconv.Atoi(strings.TrimSpace(rest))
			if err != nil {
				return Activity{}, errors.New("a command log's pid line is not understood")
			}
			a.Pid = &n
		}
	}
	for _, line := range lines[1:] {
		a.OnProducts = a.OnProducts || strings.TrimSpace(line) == cibox.ProductBoxesLine
	}
	for i := len(lines) - 1; i >= 0; i-- {
		if rest, ok := strings.CutPrefix(lines[i], exitMark); ok {
			n, err := strconv.Atoi(strings.TrimSpace(rest))
			if err != nil {
				return Activity{}, errors.New("a command log's exit line is not understood")
			}
			a.ExitCode = &n
			break
		}
	}
	if a.ExitCode == nil {
		if a.Pid != nil && *a.Pid != 0 {
			a.Running = alive(*a.Pid)
		} else {
			a.Running = age < startingFor
		}
	}
	if !a.Running && a.Action == UnreadableID {
		a.Action = ""
	}
	for i := len(lines) - 1; i >= 1; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" && !strings.HasPrefix(lines[i], "# ") {
			a.LastLine = line
			break
		}
	}
	for i := len(lines) - 1; i >= 1; i-- {
		if line := strings.TrimSpace(lines[i]); strings.HasPrefix(line, "{") && strings.HasSuffix(line, "}") {
			a.LastJSON = line
			break
		}
	}
	return a, nil
}

// LogDir is one monitor's logs folder, as a read-only file system. The first one given is the monitor's own.
type LogDir struct{ FS fs.FS }

type logFile struct {
	dir  fs.FS
	name string
	age  time.Duration
}

// logs are a folder's command logs, oldest first. They are named by their start time ("20261204-101500-123.log"); the folder
// also holds monitor.log and the install notes, which are not command logs. A folder that is not there holds none.
func logs(dir fs.FS, now time.Time) ([]logFile, error) {
	entries, err := fs.ReadDir(dir, ".")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, unavailable("a command log folder can't be read")
	}
	var found []logFile
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || name[0] < '0' || name[0] > '9' || path.Ext(name) != ".log" {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return nil, unavailable("a command log folder can't be read")
		}
		found = append(found, logFile{dir, name, now.Sub(info.ModTime())})
	}
	sort.Slice(found, func(i, j int) bool { return found[i].name < found[j].name })
	return found, nil
}

func (f logFile) parse(alive func(int) bool) Activity {
	a := Activity{Found: true, Age: f.age, Log: f.name}
	data, err := fs.ReadFile(f.dir, f.name)
	if err == nil {
		a, err = ParseLog(string(data), alive, f.age)
		a.Log = f.name
	}
	if err != nil {
		// Only this log is lost. While it may still run (it is young) it is a running command of unknown kind, so no conflicting
		// action is offered; an old one is skipped.
		a = Activity{Found: true, Age: f.age, Log: f.name, Running: f.age < startingFor}
		if a.Running {
			a.Action = UnreadableID
		}
	}
	return a
}

// sinceStart is how long ago the command of this log started, by the local time its name is (see commands.NewLog); 0 for a
// name that is no time.
func sinceStart(name string, now time.Time) time.Duration {
	stamp, _, _ := strings.Cut(name, ".")
	if len(stamp) < len("20060102-150405-000") {
		return 0
	}
	at, err := time.ParseInLocation("20060102-150405", stamp[:len("20060102-150405")], now.Location())
	if err != nil {
		return 0
	}
	return now.Sub(at)
}

// ReadActivity is the newest command of the first (own) folder with the one before it, and the actions of every command still
// running in any of the folders (the newest keepLogs of each whatever their age, and every one younger than MayRunFor).
func ReadActivity(dirs []LogDir, alive func(int) bool, now time.Time) (Activity, error) {
	var own Activity
	var running []string
	var ended []Ended
	onProducts := false
	var since time.Duration
	for i, d := range dirs {
		files, err := logs(d.FS, now)
		if err != nil {
			return Activity{}, err
		}
		if i == 0 && len(files) > 0 {
			own = files[len(files)-1].parse(alive)
			since = sinceStart(own.Log, now)
			if len(files) > 1 {
				before := files[len(files)-2].parse(alive)
				own.Previous = &before
			}
		}
		for j, f := range files {
			if j < len(files)-keepLogs && f.age >= MayRunFor {
				continue
			}
			a := f.parse(alive)
			if !a.Running {
				ended = append(ended, Ended{Action: a.Action, Well: a.ExitCode != nil && *a.ExitCode == 0, Age: a.Age, Log: a.Log, OnProducts: a.OnProducts})
				continue
			}
			running = append(running, a.Action)
			onProducts = onProducts || a.Action == "start:droplet" && a.OnProducts
		}
	}
	own.RunningActions, own.StartOnProducts, own.Ended, own.Since = running, onProducts, ended, since
	return own, nil
}

// ActivitySource asks every 15 s, every 2 s while a command runs (ActivityPace).
func ActivitySource(dirs []LogDir, alive func(int) bool, now func() time.Time) Source {
	return Named{N: "activity", L: "Last command", Do: func() (any, error) { return ReadActivity(dirs, alive, now()) }}
}

// ActivityPace asks again quickly while a command runs.
func ActivityPace(r Result) time.Duration {
	if a, ok := Value[Activity](r); ok && a.Running {
		return 2 * time.Second
	}
	return 15 * time.Second
}

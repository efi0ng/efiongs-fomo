package landing

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The words the Services Monitor shows for where a run has got to; they are read from landing.json as written here.
const (
	StageRenting   = "renting a GPU machine"
	StageSettingUp = "setting the machine up"
	StageChecking  = "checking the change"
	StageTesting   = "running the tests"
	StageTimes     = "checking test times"
	StageMerging   = "merging"
	StageFinishing = "finishing up"
	stageWaiting   = "waiting for " // + the card; the Monitor adds its minutes
)

// StageWaiting is the stage of a pod that runs and is being checked.
func StageWaiting(card string) string { return stageWaiting + card }

// StageDropped is the stage after a pod was removed, until the next one runs.
func StageDropped(card, why string) string {
	return fmt.Sprintf("%s dropped (%s); renting next", card, why)
}

var percentOf = regexp.MustCompile(`(?:^|\s)\[\s*(\d{1,3})%\]`)

// StageOfLine is the stage a line of the pod's output tells, and how far through the tests it says it is (-1: it says
// nothing of that); ok is false for a line that tells no stage.
func StageOfLine(line string) (stage string, percent int, ok bool) {
	if m := percentOf.FindStringSubmatch(line); m != nil {
		n, _ := strconv.Atoi(m[1])
		return StageTesting, min(n, 100), true
	}
	switch {
	case strings.HasPrefix(line, "timing gate:"):
		return StageTimes, -1, true
	case strings.HasPrefix(line, "== "): // the pod's own notes: the merge made (tests next), then what it decided
		if strings.Contains(line, " merged into ") {
			return StageTesting, -1, true
		}
		return StageFinishing, -1, true
	}
	return "", -1, false
}

// StageFunc tells where the run has got to. percent is -1 for none; fresh restarts the words' clock (the same words for
// a new pod).
type StageFunc func(stage string, percent int, fresh bool)

// NoStage says nothing.
func NoStage(string, int, bool) {}

// StageState is a stage as the daemon's record holds it.
type StageState struct {
	Stage   string
	Started string // when the words began: kept while they stay, as the percent moves
	Percent int    // -1 for none
}

// NewStages is a StageFunc that gives emit each change, one call at a time. A change emit does not take is given to it
// again with the next call.
func NewStages(now func() time.Time, emit func(StageState) bool) StageFunc {
	var mu sync.Mutex
	var last StageState
	var set bool
	return func(stage string, percent int, fresh bool) {
		mu.Lock()
		defer mu.Unlock()
		if set && last.Stage == stage && last.Percent == percent && !fresh {
			return
		}
		next := StageState{Stage: stage, Percent: percent, Started: now().UTC().Format("2006-01-02T15:04:05.000000-07:00")}
		if set && last.Stage == stage && !fresh {
			next.Started = last.Started
		}
		if emit(next) {
			last, set = next, true
		}
	}
}

// NewStageWriter adds the stage to the record in path, which the daemon wrote, keeping every field of it and adding
// stage_started. It writes nothing when there is no record (a run by hand), when nothing changed, or when the file
// cannot be replaced: a note of progress never stops a run. The record is replaced whole by a rename of a file of its
// own, so a reader sees the old record or the new one, never half.
func NewStageWriter(path string, now func() time.Time) StageFunc {
	return NewStages(now, func(s StageState) bool { return WriteStage(path, s) })
}

// WriteStage puts one stage in the record in path, as NewStageWriter's words say, and says whether it did.
func WriteStage(path string, s StageState) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var record map[string]json.RawMessage
	if json.Unmarshal(data, &record) != nil || record == nil {
		return false
	}
	delete(record, "progress")
	record["stage"], _ = json.Marshal(s.Stage)
	record["stage_started"], _ = json.Marshal(s.Started)
	if s.Percent >= 0 {
		record["progress"] = json.RawMessage(strconv.Itoa(s.Percent))
	}
	out, err := json.Marshal(record)
	return err == nil && replaceFile(path, out) == nil
}

// stageLine starts the line by which the pod command hands a stage to the job that runs it, where the job publishes the
// stages itself (a product box). Every line of the pod's own output starts "pod| ", so none is taken for one.
const stageLine = "@@stage "

type stageChange struct {
	Stage   string `json:"stage"`
	Percent int    `json:"percent"`
	Fresh   bool   `json:"fresh"`
}

// stageLines is the StageFunc of the pod command there.
func stageLines(out io.Writer) StageFunc {
	return func(stage string, percent int, fresh bool) {
		data, _ := json.Marshal(stageChange{stage, percent, fresh})
		fmt.Fprintf(out, "%s%s\n", stageLine, data)
	}
}

// takeStage gives stage the change a line of the pod command holds, and says whether the line was one.
func takeStage(line string, stage StageFunc) bool {
	text, ok := strings.CutPrefix(line, stageLine)
	var c stageChange
	if !ok || json.Unmarshal([]byte(text), &c) != nil {
		return false
	}
	stage(c.Stage, c.Percent, c.Fresh)
	return true
}

// replaceFile writes data to a file of its own beside path and renames it over path.
func replaceFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		for try := 0; ; try++ { // Windows refuses a rename over a file a reader has open: the reader is quick, so wait for it
			if err = os.Rename(tmp.Name(), path); err == nil || try == 9 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// leaseStages turns the lease's progress lines into the run's stage words and lines. It is the lease's Progress writer.
type leaseStages struct {
	stage     StageFunc
	say       func(string)
	maxFailed int
	buf       bytes.Buffer
	waited    map[string]bool
}

func (s *leaseStages) Write(p []byte) (int, error) {
	s.buf.Write(p)
	for {
		line, err := s.buf.ReadBytes('\n')
		if err != nil { // a line still being written waits for its end
			s.buf.Reset()
			s.buf.Write(line)
			return len(p), nil
		}
		var e struct {
			Event, Provider, Card, Why string
			PricePerHour               float64 `json:"price_per_hour"`
			FailedStarts               int     `json:"failed_starts"`
		}
		if json.Unmarshal(line, &e) == nil {
			s.event(strings.ToLower(e.Event), e.Provider, orDefault(e.Card, "a card"), e.Why, e.PricePerHour, e.FailedStarts)
		}
	}
}

func (s *leaseStages) event(kind, provider, card, why string, price float64, failed int) {
	switch kind {
	case "waiting":
		s.stage(StageRenting, -1, false)
		if why != "" && !s.waited[why] { // the pool asks again in rounds: each reason once
			s.waited[why] = true
			s.say(fmt.Sprintf("No pod yet: %s.", why))
		}
	case "running":
		s.stage(StageWaiting(card), -1, true)
		s.say(fmt.Sprintf("Renting: %s %s ($%.2f an hour) is running; checking it.", provider, card, price))
	case "dropped":
		s.stage(StageDropped(card, why), -1, false)
	case "card_pod":
		s.say(fmt.Sprintf("No CPU pod: %s; using a card pod.", why))
	case "failed_start":
		s.say(fmt.Sprintf("A pod from %s was dropped (%s); failed starts so far: %d of %d.", orDefault(provider, "the pool"), why, failed, s.maxFailed))
	}
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

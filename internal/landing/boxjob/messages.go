package boxjob

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/efi0ng/efiongs-fomo/internal/jobtoken"
)

// The fixed words of a job that ran nothing and is no test failure: the daemon waits and posts no status. Such a job
// ends with ExitWait, which is what the job service's record says to a daemon that missed the end.
const (
	OtherRelease = "other-release" // the request is of another version, or names another Factory release than the box runs
	CloneBusy    = "clone-busy"    // another job holds the box's clone, at another commit or alone
	ExitWait     = 40
)

// Stage is one change of where the run has got to, on jobs.StageSubject(box, job).
type Stage struct {
	V       int    `json:"v"`
	Job     string `json:"job"`
	Stage   string `json:"stage"`
	Started string `json:"stage_started"`      // when the words began, as landing.json writes it
	Percent *int   `json:"progress,omitempty"` // how far through the tests, when the words say
}

// End is the job's last message, on jobs.EndSubject(box, job). A daemon that was down misses it, and reads the same
// from the job service's record (the exit status, and the arguments: ParseArgs, RunID) and the log store (RecordKey).
type End struct {
	V     int    `json:"v"`
	Job   string `json:"job"`
	RunID string `json:"run_id,omitempty"` // the id the record is kept under
	Wait  string `json:"wait,omitempty"`   // OtherRelease or CloneBusy: nothing ran
	// Result is the job's own result document, when the run never started or its record was not saved; a scheduled
	// job's answer, when it could not be kept.
	Result json.RawMessage `json:"result,omitempty"`
}

// The most a box's message or record may hold. The broker takes 1 MB a message.
const (
	MaxStageBytes  = 4 << 10
	MaxResultBytes = 768 << 10
	maxEndBytes    = MaxResultBytes + 4<<10
	maxStageRunes  = 200
)

// NewStage is the message of a stage: words too long or unprintable for DecodeStage are cut or blanked, not refused.
func NewStage(job, words, started string, percent int) Stage {
	words = strings.Map(func(r rune) rune {
		if unprintable(r) {
			return ' '
		}
		return r
	}, words)
	if runes := []rune(words); len(runes) > maxStageRunes {
		words = string(runes[:maxStageRunes])
	}
	s := Stage{V: Version, Job: job, Stage: words, Started: started}
	if percent >= 0 {
		s.Percent = &percent
	}
	return s
}

// stageTime is how landing.json writes a time.
const stageTime = "2006-01-02T15:04:05.000000-07:00"

// DecodeStage is the stage message of the job's, or why it is not one.
func DecodeStage(data []byte, job string) (Stage, error) {
	var s Stage
	if len(data) > MaxStageBytes || json.Unmarshal(data, &s) != nil {
		return Stage{}, errors.New("the stage message cannot be read")
	}
	_, err := time.Parse(stageTime, s.Started)
	switch {
	case s.V != Version || s.Job != job:
		return Stage{}, fmt.Errorf("the stage message is not of version %d and the job %s", Version, job)
	case s.Stage == "" || utf8.RuneCountInString(s.Stage) > maxStageRunes || strings.IndexFunc(s.Stage, unprintable) >= 0:
		return Stage{}, errors.New("the stage message's words are not usable")
	case err != nil:
		return Stage{}, errors.New("the stage message's time is not usable")
	case s.Percent != nil && (*s.Percent < 0 || *s.Percent > 100):
		return Stage{}, errors.New("the stage message's progress is not a percentage")
	}
	return s, nil
}

func unprintable(r rune) bool { return !unicode.IsPrint(r) }

// DecodeEnd is the end message of the job's, or why it is not one.
func DecodeEnd(data []byte, job string) (End, error) {
	var e End
	if len(data) > maxEndBytes || json.Unmarshal(data, &e) != nil {
		return End{}, errors.New("the end message cannot be read")
	}
	switch {
	case e.V != Version && e.Wait != OtherRelease, e.Job != job:
		return End{}, fmt.Errorf("the end message is not of version %d and the job %s", Version, job)
	case e.RunID != "" && !jobtoken.ValidID(e.RunID):
		return End{}, errors.New("the end message's run id is not a plain id")
	case e.Wait != "" && e.Wait != OtherRelease && e.Wait != CloneBusy:
		return End{}, errors.New("the end message's word is not one of the fixed words")
	case e.Result != nil:
		if err := CheckResult(e.Result); err != nil {
			return End{}, err
		}
	}
	return e, nil
}

// CheckResult says why bytes a box gave cannot be read as a result document at all: too long, or no JSON object. What
// the document says is the daemon's to check (queue.ParseResult).
func CheckResult(data []byte) error {
	var object map[string]json.RawMessage
	if len(data) > MaxResultBytes || json.Unmarshal(data, &object) != nil || object == nil {
		return errors.New("the result is no document of at most 768 KB")
	}
	return nil
}

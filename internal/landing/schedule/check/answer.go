package check

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/landing"
	"github.com/efi0ng/efiongs-fomo/internal/landing/queue"
)

// AnswerName is the file in the check's folder that says how its run went.
const AnswerName = "job.json"

// Finding is what a check found: a key that names the set (the same key, the same set), and the issue's title and text.
type Finding struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Text  string `json:"text"`
}

// Answer is what the job leaves in the check's folder: when it started, then what the command printed, or why it failed.
type Answer struct {
	Started string   `json:"started"`
	Summary string   `json:"summary"`
	Finding *Finding `json:"finding"`
	Failed  string   `json:"failed,omitempty"` // set: the check failed, and nothing else is to be believed
}

// madeBy says whether the answer was written by the job and not left by an earlier run: it started after the service
// started the job.
func (a Answer) madeBy(started time.Time) bool {
	at, err := time.Parse(time.RFC3339Nano, a.Started)
	return err == nil && !started.IsZero() && !at.Before(started)
}

// Limit is the longest a command may run; the job service's own limit for the kind ends the job first.
const Limit = time.Hour

// Do runs the check's command in the release and leaves the answer in dir/<name>: the folder is cleared first, so an
// earlier run's answer is never this run's. The environment is the job's own. The folder holds the answer once it
// returns without an error.
func Do(ctx context.Context, run landing.Runner, c queue.Check, release, dir string, env []string, now func() time.Time) error {
	folder := filepath.Join(dir, c.Name)
	if err := os.RemoveAll(folder); err != nil {
		return err
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	answer := Answer{Started: now().UTC().Format("2006-01-02T15:04:05.000000-07:00")}
	done := run(ctx, landing.Command{Argv: c.Command, Dir: release, Env: env, Timeout: Limit})
	switch {
	case done.Err != nil:
		answer.Failed = "the command could not be run: " + done.Err.Error()
	case done.Code != 0:
		answer.Failed = fmt.Sprintf("the command exited with status %d: %s", done.Code, lastLine(done.Stderr))
	default:
		summary, finding, err := Parse(done.Stdout)
		if err != nil {
			answer.Failed = "the command's output could not be read: " + err.Error()
		} else {
			answer.Summary, answer.Finding = summary, finding
		}
	}
	data, err := json.MarshalIndent(answer, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(folder, AnswerName), append(data, '\n'), 0o644)
}

func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// Parse reads what a command printed: exactly one JSON object with a summary and, when it found something, a finding.
func Parse(stdout string) (summary string, found *Finding, err error) {
	dec := json.NewDecoder(strings.NewReader(stdout))
	var top map[string]json.RawMessage // exact key names: a struct would take "SUMMARY" for "summary"
	if err := dec.Decode(&top); err != nil || top == nil {
		return "", nil, fmt.Errorf("it is not one JSON object")
	}
	if rest, _ := io.ReadAll(dec.Buffered()); len(bytes.TrimSpace(rest)) > 0 || dec.More() {
		return "", nil, fmt.Errorf("there is more after the JSON object")
	}
	for key := range top {
		if key != "summary" && key != "finding" {
			return "", nil, fmt.Errorf("the key %q is not one it may have", key)
		}
	}
	if summary, err = text(top["summary"], "summary", false); err != nil {
		return "", nil, err
	}
	raw := top["finding"]
	if len(raw) == 0 || string(raw) == "null" {
		return summary, nil, nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return "", nil, fmt.Errorf("finding is neither an object nor null")
	}
	for key := range fields {
		if key != "key" && key != "title" && key != "text" {
			return "", nil, fmt.Errorf("the finding's key %q is not one it may have", key)
		}
	}
	f := &Finding{}
	for _, field := range []struct {
		name string
		into *string
		line bool
	}{{"key", &f.Key, true}, {"title", &f.Title, true}, {"text", &f.Text, false}} {
		if *field.into, err = text(fields[field.name], "finding "+field.name, field.line); err != nil {
			return "", nil, err
		}
	}
	if strings.Contains(f.Key, "`") {
		return "", nil, fmt.Errorf("the finding's key holds a backtick, which ends the line that names the set")
	}
	return summary, f, nil
}

// text is a JSON string that is not empty; a line must also be one line.
func text(raw json.RawMessage, name string, line bool) (string, error) {
	var s string
	if len(raw) == 0 || json.Unmarshal(raw, &s) != nil || strings.TrimSpace(s) == "" {
		return "", fmt.Errorf("%s is missing or not a text", name)
	}
	if line && strings.ContainsAny(s, "\r\n") {
		return "", fmt.Errorf("%s is more than one line", name)
	}
	return s, nil
}

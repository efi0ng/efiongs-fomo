package answer

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/review/result"
	"github.com/efi0ng/efiongs-fomo/internal/review/run"
	"github.com/efi0ng/efiongs-fomo/internal/review/scrub"
)

// files are the head's own: the result `review run` writes, its log, its heartbeat, the claim, and (when the comment could not
// be posted) the comment's text. A head's one run is one result file.
type files struct{ result, log, heartbeat, claim, comment string }

func (j *Job) filesOf(head string) files {
	base := filepath.Join(j.folder(), "catching-"+head) // the whole head: two heads with one short form are two runs
	return files{result: base + ".json", log: base + ".log", heartbeat: base + ".heartbeat.json", claim: base + ".running", comment: base + ".comment.md"}
}

// review reserves the head, runs `review run` for it and answers with what it left.
func (j *Job) review(ctx context.Context, it item, p prepared, secrets *secretSet, say func(string)) {
	f := j.filesOf(it.req.Head)
	if err := mkdir(j.folder()); err != nil {
		j.notRun(ctx, it, notRun{public: reasonCheckout, log: err.Error()})
		return
	}
	if _, err := os.Stat(f.result); err == nil { // one paid run for a head, whatever the pull request says
		j.notRun(ctx, it, notRun{public: reasonResultHere(), log: f.result + " exists"})
		return
	}
	if err := reserve(f.claim); err != nil {
		j.notRun(ctx, it, notRun{public: reasonUnfinished, log: err.Error() + "; delete the file only when no review ran for the head"})
		return
	}
	_ = os.Remove(f.heartbeat) // an earlier attempt's would be read as this one's
	sink, err := os.OpenFile(f.log, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		_ = os.Remove(f.claim) // nothing was launched
		j.notRun(ctx, it, notRun{public: reasonCheckout, log: err.Error()})
		return
	}
	say(fmt.Sprintf("review answer: %s request %d: the review of wip/%s at %.7s starts; its output is in %s", it.where(), it.req.ID, it.req.Plan, it.req.Head, f.log))
	args := append([]string{"--config", p.config, "--factory-file", p.factory, "--plan", it.req.Plan, "--branch", "wip/" + it.req.Plan, "--head", it.req.Head, "--prompt", p.review,
		"--triage-prompt", p.triage, "--result", f.result, "--heartbeat", f.heartbeat, "--asked-by", "daemon", "--asked-for", fmt.Sprintf("%s#%d", it.repo.Name, it.pr.Number)}, j.Pass...)
	if it.repo.DeployKeyFile != "" { // the last one given counts: this repository's, not one handed to all of them
		args = append(args, "--deploy-key-file", it.repo.DeployKeyFile)
	}
	// always given, also empty: the repository's settings then name no key of this machine's
	args = append(args, "--model-key-secret", it.repo.ModelKeySecret)
	out := &lineWriter{out: sink, secrets: secrets}
	code := j.Review(ctx, p.checkout, args, out)
	_ = out.Flush()
	_ = sink.Close()
	j.finish(ctx, it, p, f, code, secrets, say)
}

// reasonResultHere is the words for a head whose result file is already here.
func reasonResultHere() string { return "this head already has a review result" }

// reserve claims the head before the tool is launched (an exclusive create, so two jobs cannot both pass).
func reserve(path string) error {
	claim, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("%s is held by a review run that is going on or died holding it", filepath.Base(path))
	}
	defer claim.Close()
	_, err = fmt.Fprintf(claim, "pid %d\n", os.Getpid())
	return err
}

// finish reads the result back, keeps the record and posts the comment. A result on disk is used whatever the exit status
// (the child may die after writing it); without one only the tool's pre-lease statuses say nothing was paid for: any other
// leaves the claim, so the head is never run again.
func (j *Job) finish(ctx context.Context, it item, p prepared, f files, code int, secrets *secretSet, say func(string)) {
	data, readErr := os.ReadFile(f.result)
	prelease := code == run.ExitUsage || code == run.ExitRefused
	if readErr != nil {
		if prelease {
			_ = os.Remove(f.claim)
			say(fmt.Sprintf("review answer: the tool exited %d before leasing a pod; nothing was paid for and no result was written; its output: %s", code, f.log))
			j.notRun(ctx, it, notRun{public: reasonRefused})
			return
		}
		say(fmt.Sprintf("review answer: STOPPED: the tool exited %d and wrote no result: a pod may have been paid for; %s; check the pool and the log store before another run; the claim %s stays; its output: %s",
			code, heartbeatNote(f.heartbeat), f.claim, f.log))
		j.notRun(ctx, it, notRun{public: reasonNoResult})
		return
	}
	if clean := secrets.clean(string(data)); clean != string(data) { // the result stays on the box: no key or link in it either
		data = []byte(clean)
		if err := os.WriteFile(f.result, data, 0o600); err != nil { // an unscrubbed result must not stay: the claim does, so the head is not run again
			if rmErr := os.Remove(f.result); rmErr != nil {
				say(fmt.Sprintf("review answer: STOPPED: the result at %s could not be cleaned of secrets (%v) or removed (%v); remove it by hand", f.result, err, rmErr))
			} else {
				say(fmt.Sprintf("review answer: STOPPED: the result could not be cleaned of secrets (%v), so it was removed; the claim %s stays", err, f.claim))
			}
			j.notRun(ctx, it, notRun{public: reasonNoResult})
			return
		}
	}
	_ = os.Remove(f.claim) // a result is there: the head is answered below, or stays answered by it
	var res result.Result
	if err := json.Unmarshal(data, &res); err != nil {
		say(fmt.Sprintf("review answer: STOPPED: the result at %s cannot be read (the tool exited %d); its output: %s", f.result, code, f.log))
		j.notRun(ctx, it, notRun{public: reasonNoResult})
		return
	}
	say(fmt.Sprintf("review answer: the run %s ended (exit %d): ran %v, cost about $%.3f (pod $%.3f, model $%.3f)", res.RunID, code, res.Ran,
		res.Cost.ChargedUSD+res.Cost.ModelUSD, res.Cost.ChargedUSD, res.Cost.ModelUSD))
	j.keep(ctx, p, res, f, secrets, say)
	text := secrets.clean(it.set.Marker().Comment(res))
	if err := it.repo.GitHub.PostComment(ctx, it.pr.Number, text); err != nil {
		_ = os.WriteFile(f.comment, []byte(text), 0o600)
		say(fmt.Sprintf("review answer: %s: the cost comment could not be posted (%v); its cost is not counted until the text in %s is posted", it.where(), err, f.comment))
		j.notRun(ctx, it, notRun{public: reasonNotPosted})
		return
	}
	say(fmt.Sprintf("review answer: %s: the result of request %d is posted", it.where(), it.req.ID))
}

// heartbeatNote is what the tool's heartbeat last said, in words, for the log.
func heartbeatNote(path string) string {
	data, err := os.ReadFile(path)
	var beat struct {
		Stage string  `json:"stage"`
		Time  string  `json:"time"`
		Pod   float64 `json:"pod_usd_so_far"`
		Model float64 `json:"model_usd_so_far"`
	}
	if err != nil || json.Unmarshal(data, &beat) != nil || beat.Stage == "" {
		return "no readable heartbeat"
	}
	return fmt.Sprintf("its last heartbeat said stage %s at %s, pod $%.3f and model $%.3f so far", beat.Stage, beat.Time, beat.Pod, beat.Model)
}

var runID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// keep scrubs the run's record and uploads it to catching/<run id>/ of the log store. A failure is said and stops nothing: the
// run is paid for, and the comment must still be posted.
func (j *Job) keep(ctx context.Context, p prepared, res result.Result, f files, secrets *secretSet, say func(string)) {
	if !res.Published {
		say("review answer: the record was not written; the findings are not kept")
		return
	}
	if !runID.MatchString(res.RunID) || strings.Contains(res.RunID, "..") {
		say("review answer: the result's run id is not one a folder can have; the record is not uploaded")
		return
	}
	dir := p.recordDir
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(p.checkout, dir)
	}
	folder := filepath.Join(dir, res.RunID)
	if err := scrubFolder(folder, secrets.all()); err != nil {
		say(fmt.Sprintf("review answer: the record in %s is not uploaded: %v", folder, err))
		return
	}
	if j.Store == nil {
		say(fmt.Sprintf("review answer: no log store is set; the record is in %s", folder))
	} else if err := j.Store.PutDir(ctx, p.recordPrefix+"/"+res.RunID, folder); err != nil {
		say(fmt.Sprintf("review answer: the record could not be uploaded (%v); it is in %s", err, folder))
	}
	if log, err := os.ReadFile(f.log); err == nil { // the tool's output stays with its record, here only
		if err := os.WriteFile(filepath.Join(folder, "tool-output.log"), log, 0o600); err != nil {
			say(fmt.Sprintf("review answer: the tool's output could not be copied to %s: %v", folder, err))
		}
	}
}

// scrubFolder removes the secrets from every file under folder, in place; a file too large to clean is an error, so the
// record is not uploaded.
func scrubFolder(folder string, secrets []string) error {
	return filepath.WalkDir(folder, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		if info.Size() > scrub.MaxFileBytes {
			return fmt.Errorf("%s is too large to clean", filepath.Base(path))
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if clean := scrub.Bytes(data, secrets...); string(clean) != string(data) {
			return os.WriteFile(path, clean, info.Mode().Perm())
		}
		return nil
	})
}

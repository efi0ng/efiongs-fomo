// Package boxjob is what the central daemon and a job on a product box say to each other: the request of a pull request
// test or a scheduled job, as the arguments of the start; the stage words and the end, as messages on the box's subjects;
// and where the job's record or answer is in the log store. Both sides import it, and neither reads the other's files.
//
// The daemon treats a box's messages and records as untrusted data: a product's code runs there as root.
package boxjob

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
	"github.com/efi0ng/efiongs-fomo/internal/jobtoken"
	"github.com/efi0ng/efiongs-fomo/internal/landing"
)

// Version is the contract's: a request of another version is waited on, not run.
const Version = 1

// Request is one pull request test as a product box is asked for it: what landing.json carries, and what a box with no
// GitHub key cannot read for itself. Base is the target's commit the test is made against, and the box's clone is
// brought to it.
type Request struct {
	landing.Request

	// Release is the Factory release the daemon runs: the box must run it too, and the job's pods take it. "" when the
	// daemon has none noted, and then the box compares nothing and a pod takes the Factory's range.
	Release string
	// Started is when the daemon asked, to the second. The run id is made from it, so a daemon that missed the end
	// finds the job's record from the job service's own note of the arguments.
	Started time.Time
	// Parent is the head's first parent and ParentPassed the base that the landing bot's newest status on it says its
	// tests passed on (landing.TestedBase); both "" when there is none.
	Parent, ParentPassed string
}

// Every argument is --request-<name>=<value>: none can stand for one of the job's own flags.
const (
	argPrefix   = "--request-"
	startedForm = "20060102-150405"

	argVersion      = "version"
	argRelease      = "release"
	argJob          = "job"
	argTry          = "try"
	argHead         = "head"
	argBase         = "base"
	argBranch       = "branch"
	argPR           = "pr"
	argPlan         = "plan"
	argTarget       = "target"
	argAcceptFlaky  = "accept-flaky"
	argStarted      = "started"
	argParent       = "parent"
	argParentPassed = "parent-passed"
)

const (
	commitShape  = `[0-9a-f]{40}`
	branchShape  = `[A-Za-z0-9_][A-Za-z0-9._/-]{0,254}`
	jobShape     = `[A-Za-z0-9][A-Za-z0-9_-]{0,63}`
	releaseShape = `[A-Za-z0-9][A-Za-z0-9.+_-]{0,63}`
)

var shapes = []struct{ name, value string }{
	{argVersion, `[0-9]{1,4}`}, {argRelease, releaseShape}, {argJob, jobShape}, {argTry, `[1-9][0-9]{0,5}`},
	{argHead, commitShape}, {argBase, commitShape}, {argBranch, branchShape}, {argPR, `[0-9]{1,10}`},
	{argPlan, `[A-Za-z0-9][A-Za-z0-9._-]{0,127}`}, {argTarget, branchShape}, {argAcceptFlaky, `true|false`},
	{argStarted, `[0-9]{8}-[0-9]{6}`}, {argParent, commitShape}, {argParentPassed, commitShape},
}

// ArgsMatch are the patterns of the test kind on a product box: the job service starts no job with another argument.
var ArgsMatch = patterns()

func patterns() []string {
	out := make([]string, len(shapes))
	for i, s := range shapes {
		out[i] = argPrefix + s.name + "=(" + s.value + ")"
	}
	return out
}

var (
	wholeValue = compiled()
	jobID      = regexp.MustCompile(`^` + jobShape + `$`)
	notIDChar  = regexp.MustCompile(`[^a-z0-9-]`)
)

func compiled() map[string]*regexp.Regexp {
	out := map[string]*regexp.Regexp{}
	for _, s := range shapes {
		out[s.name] = regexp.MustCompile(`^(` + s.value + `)$`)
	}
	return out
}

// Args are the request as the arguments of the start. A field that is empty is left out.
func (r Request) Args() []string {
	var out []string
	add := func(name, value string) {
		if value != "" {
			out = append(out, argPrefix+name+"="+value)
		}
	}
	add(argVersion, strconv.Itoa(Version))
	add(argRelease, r.Release)
	add(argJob, r.Job)
	add(argTry, strconv.Itoa(r.Try))
	add(argHead, r.Head)
	add(argBase, r.Base)
	add(argBranch, r.Branch)
	add(argPR, strconv.Itoa(r.PR))
	add(argPlan, r.Plan)
	add(argTarget, r.Target)
	add(argAcceptFlaky, strconv.FormatBool(r.AcceptFlaky))
	add(argStarted, r.Started.UTC().Format(startedForm))
	add(argParent, r.Parent)
	add(argParentPassed, r.ParentPassed)
	return out
}

// IsArg says whether a command line's argument is one of a request's.
func IsArg(arg string) bool { return strings.HasPrefix(arg, argPrefix) }

// ErrOtherVersion is a request of another version: nothing but its job id is read.
var ErrOtherVersion = errors.New("the request is of another version")

// ParseArgs is the request the arguments hold: a start's, or those of the job service's record of it.
func ParseArgs(args []string) (Request, error) {
	values := map[string]string{}
	var bad error
	for _, arg := range args {
		name, value, ok := strings.Cut(strings.TrimPrefix(arg, argPrefix), "=")
		if _, again := values[name]; !IsArg(arg) || !ok || again {
			bad = fmt.Errorf("%q is not an argument of a request, or is given twice", arg)
			continue
		}
		values[name] = value
	}
	// The version is read before anything else: another version may hold what this one would refuse.
	if v, ok := values[argVersion]; ok && v != strconv.Itoa(Version) {
		var r Request
		if jobID.MatchString(values[argJob]) {
			r.Job = values[argJob]
		}
		return r, ErrOtherVersion
	}
	if bad != nil {
		return Request{}, bad
	}
	for name, value := range values {
		if shape := wholeValue[name]; shape == nil || !shape.MatchString(value) {
			return Request{}, fmt.Errorf("the request's %s %q is not usable", name, value)
		}
	}
	for _, name := range []string{argVersion, argJob, argTry, argHead, argBase, argBranch, argTarget, argStarted} {
		if values[name] == "" {
			return Request{}, fmt.Errorf("the request has no %s", name)
		}
	}
	started, err := time.Parse(startedForm, values[argStarted])
	if err != nil {
		return Request{}, fmt.Errorf("the request's %s %q is not a time", argStarted, values[argStarted])
	}
	try, _ := strconv.Atoi(values[argTry])
	pr, _ := strconv.Atoi(values[argPR])
	r := Request{
		Request: landing.Request{Job: values[argJob], Try: try, Head: values[argHead], Base: values[argBase], Branch: values[argBranch],
			PR: pr, Plan: values[argPlan], Target: values[argTarget], AcceptFlaky: values[argAcceptFlaky] == "true"},
		Release: values[argRelease], Started: started, Parent: values[argParent], ParentPassed: values[argParentPassed],
	}
	if (r.Parent == "") != (r.ParentPassed == "") {
		return Request{}, errors.New("the request's parent and the base it passed on come together")
	}
	return r, r.Check()
}

// Refusal is why a box on release does not run the request, as the fixed word, or "".
func (r Request) Refusal(release string) string {
	if r.Release != "" && r.Release != release {
		return OtherRelease
	}
	return ""
}

const maxID = 64 // jobtoken's longest job id

// RunID is the run's id: landing.RunID of the start's time. A plan slug too long or odd for a job token is shortened
// and rewritten, since a box with no bucket key stores nothing without one.
func (r Request) RunID() string {
	id := landing.RunID(r.Plan, r.Head, r.Started.UTC())
	if jobtoken.ValidID(id) {
		return id
	}
	plan := notIDChar.ReplaceAllString(strings.ToLower(r.Plan), "-")
	if over := len(landing.RunID(plan, r.Head, r.Started)) - maxID; over > 0 {
		plan = plan[:len(plan)-over]
	}
	return landing.RunID(plan, r.Head, r.Started.UTC())
}

// RecordKey is where a product box keeps the job's record, below ci-logs/ (landing.Store's keys): in the folder of the
// run's own token, whatever the project's log_prefix is.
func RecordKey(runID string) string { return path.Join("runs", runID, "record.json") }

// Statuses answers for the parent from the request, so a product box needs no GitHub key to ask whether a retest may
// run the static checks alone (landing.Env's Statuses).
func (r Request) Statuses(bot string) func(context.Context, string) ([]githubapp.Status, error) {
	return func(_ context.Context, sha string) ([]githubapp.Status, error) {
		if r.ParentPassed == "" || sha != r.Parent {
			return nil, nil
		}
		return []githubapp.Status{{Context: landing.StatusContext, Creator: bot, State: "success", Description: landing.PassedText(r.ParentPassed)}}, nil
	}
}

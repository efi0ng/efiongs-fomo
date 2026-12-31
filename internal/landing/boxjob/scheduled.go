package boxjob

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
)

// The scheduled jobs a product box runs for the central daemon's scheduler, its full suite and the product's checks, are
// asked for with their job id and the daemon's release. The answer is the job.json the job leaves in its folder. The box
// keeps it in the job's own folder of the log store (AnswerKey) and says its end as a test's does; an answer it could not
// keep travels in End.Result.

// SuiteKind and CheckKind are the job kinds of a product box's scheduled jobs, and UpdateKind the one that starts its
// self-update, as the central daemon and the box name them: each box's own, so no two share a job id.
func SuiteKind(box string) string        { return "full-suite-" + box }
func CheckKind(box, check string) string { return "check-" + check + "-" + box }
func UpdateKind(box string) string       { return "box-update-" + box }

// AnswerKey is where a product box keeps a scheduled job's answer, below ci-logs/: the folder of the job's own token.
func AnswerKey(job string) string { return path.Join("runs", job, "answer.json") }

// Scheduled is a scheduled job as a product box is asked for it. Release is as Request's.
type Scheduled struct {
	Job, Release string
	// Head is the commit of the target a full run is asked for on; "" for a scheduled job, which tests the target's head.
	Head string
}

var scheduledArgs = []string{argVersion, argRelease, argJob, argHead}

// ScheduledArgsMatch are the patterns of a product box's suite and check kinds.
var ScheduledArgsMatch = slices.DeleteFunc(patterns(), func(p string) bool {
	return !slices.ContainsFunc(scheduledArgs, func(name string) bool { return strings.HasPrefix(p, argPrefix+name+"=") })
})

// Args are the request as the arguments of the start.
func (s Scheduled) Args() []string {
	out := []string{argPrefix + argVersion + "=" + strconv.Itoa(Version)}
	if s.Release != "" {
		out = append(out, argPrefix+argRelease+"="+s.Release)
	}
	out = append(out, argPrefix+argJob+"="+s.Job)
	if s.Head != "" {
		out = append(out, argPrefix+argHead+"="+s.Head)
	}
	return out
}

// ParseScheduled is the scheduled job the arguments ask for. As ParseArgs, a request of another version gives its job id
// alone, with ErrOtherVersion.
func ParseScheduled(args []string) (Scheduled, error) {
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
	var s Scheduled
	if jobID.MatchString(values[argJob]) {
		s.Job = values[argJob]
	}
	if v, ok := values[argVersion]; ok && v != strconv.Itoa(Version) {
		return s, ErrOtherVersion
	}
	for name, value := range values {
		if bad == nil && (!slices.Contains(scheduledArgs, name) || !wholeValue[name].MatchString(value)) {
			bad = fmt.Errorf("the request's %s %q is not usable", name, value)
		}
	}
	if bad == nil && (values[argVersion] == "" || s.Job == "") {
		bad = errors.New("the request has no version or no job")
	}
	if bad != nil {
		return Scheduled{}, bad
	}
	s.Release, s.Head = values[argRelease], values[argHead]
	return s, nil
}

// Refusal is why a box on release does not run the job, as the fixed word, or "".
func (s Scheduled) Refusal(release string) string {
	return Request{Release: s.Release}.Refusal(release)
}

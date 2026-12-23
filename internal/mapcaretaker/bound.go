package mapcaretaker

import (
	"regexp"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/review/config"
)

// RunIDPattern and CardPattern are the two arguments the schedule starts the audit's job with: the run's id (a UTC date
// and time) and a card's file name. The job service accepts a start only when each argument matches one of them whole.
const (
	RunIDPattern = `\d{8}-\d{6}`
	CardPattern  = `[A-Za-z0-9][A-Za-z0-9._-]*\.md`
)

var (
	runIDRe = regexp.MustCompile(`\A` + RunIDPattern + `\z`)
	cardRe  = regexp.MustCompile(`\A` + CardPattern + `\z`)
)

// ValidRunID and ValidCard say whether an argument is one the job service would have let through.
func ValidRunID(s string) bool { return runIDRe.MatchString(s) }
func ValidCard(s string) bool  { return cardRe.MatchString(s) }

// BoundMargin is what a run takes beside the session's own stages: the job's fetch of the target's head, and the lease's release and the record's
// return after the last stage.
const BoundMargin = 2 * time.Minute

// SessionBound is the longest one run of the session settings can take: the wait for a pod, each stage's limit, the second pass, and the
// after command (the second pass's prompt command runs under the same limit, so a session with one counts it twice). The job's time limit must cover it,
// or the job service would kill a run that had paid for its pod.
func SessionBound(c config.Config) time.Duration {
	l := c.Limits
	seconds := l.SetupS + l.InstallS + l.HarnessS + l.AfterS
	if c.Commands.SecondPrompt != "" {
		seconds += l.SecondS + l.AfterS
	}
	return c.Wait() + time.Duration(seconds)*time.Second + BoundMargin
}

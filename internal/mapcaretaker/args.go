package mapcaretaker

import "regexp"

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

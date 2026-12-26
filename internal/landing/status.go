package landing

import (
	"regexp"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

// StatusContext is the commit status the landing posts; only the landing bot's are trusted.
const StatusContext = "landing/tests"

// The two texts of a success. The daemon writes them and the job's static-only retest reads them back, so both come
// from this one definition: a success names the base commit the tests ran on, in full.
const (
	passedWords   = "Tests passed on "
	noChecksWords = "No checks needed on "
)

var passed = regexp.MustCompile(`^(?:` + passedWords + `|` + noChecksWords + `)([0-9a-f]{40})$`)

// PassedText is the description of a success whose tests ran on base.
func PassedText(base string) string { return passedWords + base }

// NoChecksText is the description of a success whose diff needed no tests or checks, on base.
func NoChecksText(base string) string { return noChecksWords + base }

// PassedBase is the base commit a success description names, and false for any other text.
func PassedBase(description string) (string, bool) {
	m := passed.FindStringSubmatch(description)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// TestedBase is the base a commit's tests passed on, as the landing bot's newest status of rows (newest first) says it:
// only that bot's newest answer counts.
func TestedBase(rows []githubapp.Status, bot string) (string, bool) {
	for _, row := range rows {
		if row.Context == StatusContext && row.Creator == bot {
			if row.State != "success" {
				return "", false
			}
			return PassedBase(row.Description)
		}
	}
	return "", false
}

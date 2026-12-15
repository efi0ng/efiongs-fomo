package plansubmit

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/planconf"
)

// slugPattern is a plan slug: a team key of one to five letters, the issue number, an optional title.
var slugPattern = regexp.MustCompile(`^([a-z]{1,5})-(\d+)(?:-.*)?$`)

// Issue is the issue key `<KEY>-<n>` a plan slug names, so that `Closes <KEY>-<n>` can close it.
func Issue(slug string) (string, error) {
	m := slugPattern.FindStringSubmatch(slug)
	if m == nil {
		return "", fmt.Errorf("%q is not a plan slug of the form <key>-<n>-<title>: the PR could not say which issue it closes", slug)
	}
	return strings.ToUpper(m[1]) + "-" + m[2], nil
}

// ChangedCheckConfig is the changed paths that are the checks' own config: a file by its exact path, a folder (an
// entry ending in a slash) by prefix.
func ChangedCheckConfig(changed, config []string) []string {
	found := []string{}
	for _, path := range changed {
		for _, entry := range config {
			if strings.HasSuffix(entry, "/") && strings.HasPrefix(path, entry) || path == entry {
				found = append(found, path)
				break
			}
		}
	}
	return found
}

// Text is the title and body of a plan's PR. `Closes` is what closes the plan's issue once the PR merges. The review
// text is kept as written with its trailing whitespace trimmed and the draft marker removed; hasReview false says
// `Review: not made`. A draft body ends in the marker.
func Text(slug, issue, review string, hasReview, draft bool, pr planconf.PRBody, checkConfig []string) (title, body string) {
	text := "Review: not made"
	if hasReview {
		text = strings.TrimRight(review, " \t\r\n")
		if pr.DraftMarker != "" {
			text = strings.TrimRight(strings.ReplaceAll(review, pr.DraftMarker, ""), " \t\r\n")
		}
	}
	body = "Closes " + issue + "\n\n"
	if pr.OpenedBy != "" {
		body += pr.OpenedBy + "\n\n"
	}
	body += text + "\n"
	if len(checkConfig) > 0 {
		body += "\n"
		for _, path := range checkConfig {
			body += "Changes the checks' own config: `" + path + "`\n"
		}
	}
	if draft && pr.DraftMarker != "" {
		body += "\n" + pr.DraftMarker + "\n"
	}
	return fmt.Sprintf("Land %s (%s)", slug, issue), body
}

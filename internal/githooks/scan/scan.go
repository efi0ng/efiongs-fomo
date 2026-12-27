// Package scan is the Factory's own checks of what a commit or a push would publish: secrets (gitleaks) always, and,
// where a project turns them on, its private terms and its no-reply addresses. Every check fails closed: what it cannot
// read is a refusal. No output holds a secret or a matching line.
package scan

import (
	"strings"
	"unicode"
)

// Scanner checks one worktree. It runs git and gitleaks with the hook's own environment, so a commit of some files is
// judged by the index git made for it (GIT_INDEX_FILE).
type Scanner struct {
	Dir             string // the worktree
	PrivateTerms    bool
	NoreplyIdentity bool
	LookPath        func(string) (string, error)
	Say             func(format string, a ...any)
}

// printable keeps a file's name from writing control characters to the terminal.
func printable(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '?'
		}
		return r
	}, name)
}

// short is a commit id as a refusal names it.
func short(id string) string { return id[:min(len(id), 8)] }

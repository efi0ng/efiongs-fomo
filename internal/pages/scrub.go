package pages

import (
	"regexp"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/githubapp"
)

var (
	addressUser = regexp.MustCompile(`(://)[^/@\s]+@`)
	// Header lines git may print (the user part of an address is gone first), and bare tokens.
	authHeader  = regexp.MustCompile(`(?i)((?:proxy-)?authorization\W*)(?:(?:basic|bearer|token)\s+)?[^\s'"]+`)
	githubToken = regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{16,}|github_pat_[A-Za-z0-9_]{16,})`)
	schemeValue = regexp.MustCompile(`(?i)\b(?:basic|bearer)\s+[A-Za-z0-9._~+/=-]{8,}`)
)

// scrub keeps the pages repository (address and owner/name), the user part of an address, the helper command and token forms out of any output.
func scrub(s *Settings, text string) string {
	if s.Helper != "" {
		text = strings.ReplaceAll(text, s.Helper, "<helper>")
	}
	for _, address := range repositoryNames(s.Repository) {
		text = strings.ReplaceAll(text, address, "<repository>")
	}
	text = addressUser.ReplaceAllString(text, "${1}")
	text = authHeader.ReplaceAllString(text, "${1}<hidden>")
	text = githubToken.ReplaceAllString(text, "<hidden>")
	text = schemeValue.ReplaceAllString(text, "<hidden>")
	return strings.TrimSpace(text)
}

// repositoryNames is the address, longest first, then its owner/name: git and the App both print either.
func repositoryNames(address string) []string {
	if address == "" {
		return nil
	}
	names := []string{address}
	if repo, err := githubapp.RepoFromRemote(address); err == nil {
		names = append(names, repo)
	}
	return names
}

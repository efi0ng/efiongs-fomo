package scan

import (
	"strings"
)

const noreply = "@users.noreply.github.com"

// identity checks an author, committer or tagger, "Name <email>" and whatever follows.
func (s Scanner) identity(label, ident string, list *terms) bool {
	open, end := strings.LastIndex(ident, "<"), strings.LastIndex(ident, ">")
	email := ""
	if open >= 0 && end > open {
		email = ident[open+1 : end]
	}
	if list != nil {
		list.check(label+" identity", []byte(ident[:max(end+1, 0)]))
	}
	if s.NoreplyIdentity && !strings.HasSuffix(email, noreply) {
		s.Say("refused: %s email is not a users.noreply.github.com address", label)
		return false
	}
	return true
}

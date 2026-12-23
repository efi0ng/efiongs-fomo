package mapcaretaker

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

const regularFile = "100644"

// Guard is why the diff is not just the named card modified in place, or nil. A split may add one new card, linked
// from the index and from the named card, and change the index for it; anything else, and a protected card, is a stop.
//
// raw is `git diff --raw --no-renames -z HEAD`, untracked is `git ls-files --others --exclude-standard -z` and read
// gives a working file's text.
func Guard(raw, untracked string, s Settings, card string, read func(path string) string) []string {
	cardPath, index := s.CardPath(card), s.IndexPath()
	newCard := regexp.MustCompile("^" + regexp.QuoteMeta(s.CardDir) + `/[a-z0-9][a-z0-9-]*\.md$`)
	var problems, added []string
	indexChanged := false
	if s.IsProtected(card) {
		problems = append(problems, fmt.Sprintf("%s is a protected card", cardPath))
	}
	for _, file := range strings.Split(untracked, "\x00") {
		switch {
		case file == "":
		case newCard.MatchString(file) && file != index && !s.IsProtected(path.Base(file)):
			added = append(added, file)
		default:
			problems = append(problems, "untracked file "+file)
		}
	}
	if len(added) > 1 {
		problems = append(problems, fmt.Sprintf("a split adds one new card, not %d", len(added)))
	}
	tokens := strings.Split(raw, "\x00")
	for i := 0; i+1 < len(tokens); i += 2 {
		fields := strings.Fields(strings.TrimPrefix(tokens[i], ":"))
		file := tokens[i+1]
		switch {
		case len(fields) < 5:
			problems = append(problems, fmt.Sprintf("the diff entry for %s is unreadable", file))
		case file != cardPath && file != index:
			problems = append(problems, file+" is not the named card")
		case fields[4] != "M" || fields[0] != regularFile || fields[1] != regularFile:
			problems = append(problems, fmt.Sprintf("%s is not a plain modification (status %s, mode %s -> %s)", file, fields[4], fields[0], fields[1]))
		case file == index && len(added) == 0:
			problems = append(problems, index+" changed without a new card")
		default:
			indexChanged = indexChanged || file == index
		}
	}
	if len(added) > 0 && !indexChanged {
		problems = append(problems, index+" is not changed for the new card: a split adds its index line")
	}
	for _, file := range added {
		link := "](" + path.Base(file) + ")"
		if !strings.Contains(read(index), link) {
			problems = append(problems, fmt.Sprintf("new card %s is not linked from the index", file))
		}
		if !strings.Contains(read(cardPath), link) {
			problems = append(problems, fmt.Sprintf("new card %s is not pointed to from the named card", file))
		}
	}
	return problems
}

package mapaudit

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Verdict is what the judge finds in a clone. Stop is why the audit must end (the guard); Failures are the card's own
// failures, which leave the card out; NewCards are the paths of the cards a split added.
type Verdict struct {
	Stop, Failures, NewCards []string
}

// Ok is true when nothing stops the audit and the card passed.
func (v Verdict) Ok() bool { return len(v.Stop) == 0 && len(v.Failures) == 0 }

// Verify judges the clone at root, where the pass edited card (a file name): the guard first, then the acceptance check
// against the report text. A git command that fails is an error, never an empty diff.
func Verify(root string, s Settings, card, report string) (Verdict, error) {
	raw, err := gitOut(root, "diff", "--raw", "--no-renames", "-z", "HEAD")
	if err != nil {
		return Verdict{}, err
	}
	untracked, err := gitOut(root, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return Verdict{}, err
	}
	disk := func(file string) string { text, _ := readFile(root, file); return text }
	if stop := Guard(raw, untracked, s, card, disk); len(stop) > 0 {
		return Verdict{Stop: stop}, nil
	}
	if strings.Trim(untracked, "\x00") != "" {
		// a split adds one index line; the guard only knows the index changed
		diff, err := gitOut(root, "diff", "-U0", "HEAD", "--", s.IndexPath())
		if err != nil {
			return Verdict{}, err
		}
		if why := indexEditWhy(diff); why != "" {
			return Verdict{Stop: []string{s.IndexPath() + " " + why}}, nil
		}
	}
	cardPath := s.CardPath(card)
	old, err := gitOut(root, "show", "HEAD:"+cardPath)
	if err != nil {
		return Verdict{}, err
	}
	var verdict Verdict
	var newTexts []string
	for _, file := range strings.Split(untracked, "\x00") {
		if file != "" {
			verdict.NewCards = append(verdict.NewCards, file)
			newTexts = append(newTexts, disk(file))
		}
	}
	verdict.Failures = Check(Edit{
		Card: cardPath, Old: old, New: disk(cardPath), NewCards: newTexts,
		Report:    NewGrammar(s.CardDir).Parse(report, cardPath),
		ReadPlace: func(file string) (string, bool) { return readFile(root, file) },
	})
	return verdict, nil
}

// Settle is Verify, and a card that fails is restored to the audited head and its split goes with it. A stop restores
// nothing: the audit ends there.
func Settle(root string, s Settings, card, report string) (Verdict, error) {
	verdict, err := Verify(root, s, card, report)
	if err != nil || len(verdict.Failures) == 0 {
		return verdict, err
	}
	return verdict, Restore(root, s, card, verdict.NewCards)
}

// readFile is the text of a regular file inside root: a path that leaves root, by `..` or a link, is not one.
func readFile(root, file string) (string, bool) {
	local := filepath.FromSlash(file)
	if !filepath.IsLocal(local) {
		return "", false
	}
	absRoot, absErr := filepath.Abs(root)
	if absErr != nil {
		return "", false
	}
	full, err := filepath.EvalSymlinks(filepath.Join(absRoot, local))
	base, baseErr := filepath.EvalSymlinks(absRoot)
	if err != nil || baseErr != nil || !strings.HasPrefix(full, base+string(filepath.Separator)) {
		return "", false
	}
	if info, err := os.Stat(full); err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	data, err := os.ReadFile(full)
	return strings.ReplaceAll(string(data), "\r\n", "\n"), err == nil
}

func gitOut(root string, args ...string) (string, error) { return gitEnv(root, nil, args...) }

// gitEnv is gitOut with more variables in the command's environment; the last of a name wins.
func gitEnv(root string, env []string, args ...string) (string, error) {
	var out, errs bytes.Buffer
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s failed: %w", args[0], errors.New(strings.TrimSpace(errs.String())))
	}
	return strings.ReplaceAll(out.String(), "\r\n", "\n"), nil
}

// Restore puts card back to the audited head, and with it its split: the index and the new cards.
func Restore(root string, s Settings, card string, newCards []string) error {
	paths := []string{s.CardPath(card)}
	if len(newCards) > 0 {
		paths = append(paths, s.IndexPath())
	}
	if _, err := gitOut(root, append([]string{"checkout", "HEAD", "--"}, paths...)...); err != nil {
		return err
	}
	if len(newCards) > 0 {
		_, err := gitOut(root, append([]string{"clean", "-fq", "--"}, newCards...)...)
		return err
	}
	return nil
}

// Head is the clone's head commit.
func Head(root string) (string, error) {
	out, err := gitOut(root, "rev-parse", "HEAD")
	return strings.TrimSpace(out), err
}

// indexEditWhy is why a diff of the index is more than one added entry, "" when it is not: at most one line more, and
// every line it removes is still in a line it adds (an entry added to a line).
func indexEditWhy(diff string) string {
	var added, removed []string
	for _, line := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"):
		case strings.HasPrefix(line, "+"):
			added = append(added, line[1:])
		case strings.HasPrefix(line, "-"):
			removed = append(removed, line[1:])
		}
	}
	if len(added)-len(removed) != 1 && !(len(added) == len(removed) && len(added) > 0) {
		return fmt.Sprintf("changed by %d added and %d removed lines: a split adds one entry for its new card", len(added), len(removed))
	}
	for _, r := range removed {
		kept := false
		for _, a := range added {
			kept = kept || strings.Contains(a, strings.TrimSpace(r))
		}
		if !kept {
			return fmt.Sprintf("lost the line %q: a split adds one entry for its new card and keeps the rest", clip(strings.TrimSpace(r), 70))
		}
	}
	return ""
}

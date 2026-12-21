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

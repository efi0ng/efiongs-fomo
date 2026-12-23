package mapcaretaker

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// FirstPass is what the judge made of the map caretaker's pass over a card: whether the audit must stop, whether the card's
// edit is kept, and the tree it left (a second pass may change it, and then it is put back as it was here).
type FirstPass struct {
	Card string `json:"card"`
	// Stop is why the audit must end: the pass changed what it may not.
	Stop []string `json:"stop,omitempty"`
	// Unfinished is why the card's edit (and its split) was undone, "" when it is kept.
	Unfinished string `json:"unfinished,omitempty"`
	// NewCards are the paths of the cards a kept split added.
	NewCards []string `json:"new_cards,omitempty"`
	// Files are the clone's changed files as judged: path to text.
	Files map[string][]byte `json:"files,omitempty"`
}

// Reviewed is true when the pass said `reviewed in full` and its edit passed every check of the judge.
func (f FirstPass) Reviewed() bool { return len(f.Stop) == 0 && f.Unfinished == "" }

// JudgeFirst judges the pass's edit of card in the clone at root against its final message: the guard, the verdict line, the
// word limit and the acceptance check. An edit that fails any of them is undone with its split; that is the one place
// the decision to keep a card's edit is made. A cut the pass was unsure of is a line that stays, which the acceptance
// check holds to its report lines.
func JudgeFirst(root string, s Settings, card, final string) (FirstPass, error) {
	found := FirstPass{Card: card}
	cardPath := s.CardPath(card)
	verdict, err := Verify(root, s, card, final)
	if err != nil {
		return found, err
	}
	if len(verdict.Stop) > 0 {
		found.Stop = verdict.Stop
		return found, nil
	}
	if why := NewGrammar(s.CardDir).Verdicts(final, []string{cardPath})[cardPath]; why != "" {
		found.Unfinished = why
	} else if found.Unfinished, err = unfinishedWhy(root, s, cardPath, verdict); err != nil {
		return found, err
	}
	if found.Unfinished != "" {
		err = Restore(root, s, card, verdict.NewCards)
	} else {
		found.NewCards = verdict.NewCards
	}
	if err != nil {
		return found, err
	}
	found.Files, err = snapshot(root)
	return found, err
}

// unfinishedWhy is why a card the pass reviewed in full is still left out: over its word limit (a split that could not
// bring a card under it undoes the split), or a failed acceptance check; "" when it is kept.
func unfinishedWhy(root string, s Settings, cardPath string, verdict Verdict) (string, error) {
	counts, err := Counts(root, s, append([]string{cardPath}, verdict.NewCards...))
	if err != nil {
		return "", err
	}
	over := counts[cardPath].Over()
	for _, p := range verdict.NewCards {
		over = over || counts[p].Over()
	}
	switch {
	case over && len(verdict.NewCards) > 0:
		return "its split could not bring it under the word limit", nil
	case over:
		return fmt.Sprintf("over the word limit (%d body words; the limit is %d)", counts[cardPath].Words, counts[cardPath].Limit), nil
	case len(verdict.Failures) > 0:
		return fmt.Sprintf("the acceptance check failed: %s; %d in all", clip(verdict.Failures[0], 200), len(verdict.Failures)), nil
	}
	return "", nil
}

// Rejudge is the first pass as the submit finds it. With a saved judgement (the prompt command's) the clone is put back
// to the tree that was judged, so nothing a later pass changed is used, and the saved decision stands. Without one the
// clone is judged now. The names of the files a later pass changed are returned.
func Rejudge(root string, s Settings, card, final, stateFile string) (FirstPass, []string, error) {
	saved, err := LoadState(stateFile)
	if errors.Is(err, os.ErrNotExist) {
		found, err := JudgeFirst(root, s, card, final)
		return found, nil, err
	}
	if err != nil {
		return FirstPass{}, nil, err
	}
	if len(saved.Stop) > 0 {
		return saved, nil, nil
	}
	touched, err := saved.Reapply(root)
	if err != nil || !saved.Reviewed() {
		return saved, touched, err
	}
	again, err := JudgeFirst(root, s, card, final)
	return again, touched, err
}

// SaveState writes the judgement to file.
func SaveState(file string, f FirstPass) error {
	data, err := json.Marshal(f)
	if err != nil {
		return err
	}
	return os.WriteFile(file, data, 0o644)
}

// LoadState reads a saved judgement; a missing file is os.ErrNotExist.
func LoadState(file string) (FirstPass, error) {
	var f FirstPass
	data, err := os.ReadFile(file)
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return FirstPass{}, fmt.Errorf("%s is not a saved judgement: %w", file, err)
	}
	return f, nil
}

// Reapply puts the clone's tree back to the judged one when it differs, and names the files it differed in: every
// changed path is restored to the audited head, then the judged files are written.
func (f FirstPass) Reapply(root string) ([]string, error) {
	now, err := snapshot(root)
	if err != nil {
		return nil, err
	}
	var touched []string
	for p, data := range now {
		if was, ok := f.Files[p]; !ok || data == nil || !bytes.Equal(was, data) {
			touched = append(touched, p)
		}
	}
	for p := range f.Files {
		if _, ok := now[p]; !ok {
			touched = append(touched, p)
		}
	}
	if len(touched) == 0 {
		return nil, nil
	}
	sort.Strings(touched)
	tracked, untracked, err := changedPaths(root)
	if err != nil {
		return touched, err
	}
	if len(tracked) > 0 {
		if _, err := gitOut(root, append([]string{"checkout", "HEAD", "--"}, tracked...)...); err != nil {
			return touched, err
		}
	}
	for _, p := range untracked {
		if err := os.Remove(filepath.Join(root, filepath.FromSlash(p))); err != nil {
			return touched, err
		}
	}
	for p, data := range f.Files {
		local := filepath.FromSlash(p)
		if !filepath.IsLocal(local) {
			return touched, fmt.Errorf("the saved judgement names %q, which is outside the clone", p)
		}
		full := filepath.Join(root, local)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return touched, err
		}
		if err := os.WriteFile(full, data, 0o644); err != nil {
			return touched, err
		}
	}
	return touched, nil
}

// changedPaths are the files that differ from the audited head: tracked ones (any change) and untracked ones.
func changedPaths(root string) (tracked, untracked []string, err error) {
	raw, err := gitOut(root, "diff", "--raw", "--no-renames", "-z", "HEAD")
	if err != nil {
		return nil, nil, err
	}
	tokens := strings.Split(raw, "\x00")
	for i := 0; i+1 < len(tokens); i += 2 {
		tracked = append(tracked, tokens[i+1])
	}
	others, err := gitOut(root, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, nil, err
	}
	for _, p := range strings.Split(others, "\x00") {
		if p != "" {
			untracked = append(untracked, p)
		}
	}
	return tracked, untracked, nil
}

// snapshot is the text of every changed file, nil for one that is gone.
func snapshot(root string) (map[string][]byte, error) {
	tracked, untracked, err := changedPaths(root)
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for _, p := range append(tracked, untracked...) {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
		if err != nil {
			data = nil
		}
		files[p] = data
	}
	return files, nil
}

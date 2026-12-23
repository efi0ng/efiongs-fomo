package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/mapcaretaker"
)

// finalOf is the text of a pass's final message: the file the review session names in variable, "" when it names none
// or the pass left no file.
func finalOf(variable string) (string, error) {
	file := os.Getenv(variable)
	if file == "" {
		return "", nil
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return string(data), err
}

// outDir is --out, else the review session's out folder.
func (a args) outDir() string {
	if a.out != "" {
		return a.out
	}
	return os.Getenv("REVIEW_OUT")
}

func (a args) stateFile() string {
	if a.state != "" {
		return a.state
	}
	return filepath.Join(a.outDir(), "map-caretaker-state.json")
}

func needCard(a args, command string) error {
	if a.card == "" {
		return fmt.Errorf("%s needs --card", command)
	}
	return nil
}

// prompt prints the first pass's prompt.
func prompt(a args, s mapcaretaker.Settings, _ io.Reader, out io.Writer) (int, error) {
	if err := needCard(a, "prompt"); err != nil {
		return 0, err
	}
	text, err := mapcaretaker.MapPrompt(a.root, s, a.card, fmt.Sprintf("%s accept --settings %s --card %s --report - <<'REPORT'", a.program, a.settings, a.card))
	if err != nil {
		return 0, err
	}
	_, err = io.WriteString(out, text)
	return 0, err
}

// invariantPrompt judges the first pass's edit, undoes it when it fails, saves what it judged, and prints the second
// pass's prompt, or nothing when the card's list needs no judging or the audit must stop.
func invariantPrompt(a args, s mapcaretaker.Settings, _ io.Reader, out io.Writer) (int, error) {
	if err := needCard(a, "invariant-prompt"); err != nil {
		return 0, err
	}
	if err := headIs(a.root, os.Getenv("REVIEW_HEAD")); err != nil {
		return 0, err
	}
	final, err := finalOf("REVIEW_FIRST_FINAL")
	if err != nil {
		return 0, err
	}
	pass, err := mapcaretaker.JudgeFirst(a.root, s, a.card, final)
	if err != nil {
		return 0, err
	}
	if err := mapcaretaker.SaveState(a.stateFile(), pass); err != nil {
		return 0, err
	}
	if len(pass.Stop) > 0 {
		return 0, nil
	}
	due, err := mapcaretaker.Pending(a.root, a.mapCheck, s.CardPath(a.card))
	if err != nil || !due {
		return 0, err
	}
	text, err := mapcaretaker.InvariantPrompt(a.root, s, a.card)
	if err != nil {
		return 0, err
	}
	_, err = io.WriteString(out, text)
	return 0, err
}

// headIs is an error unless the clone's head is want ("" asks nothing).
func headIs(root, want string) error {
	if want == "" {
		return nil
	}
	got, err := mapcaretaker.Head(root)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("the clone's head moved from %.7s to %.7s: a pass committed or reset", want, strings.TrimSpace(got))
	}
	return nil
}

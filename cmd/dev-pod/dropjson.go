package main

import (
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/devpod"
)

// dropOut is what `drop --json` prints, whatever the outcome: the pod, whether it was dropped, why it was refused
// (unpushed, look_failed or no_answer; null when it was not refused) and the lines that say what happened.
type dropOut struct {
	Name    string   `json:"name"`
	Dropped bool     `json:"dropped"`
	Refused *string  `json:"refused"`
	Lines   []string `json:"lines"`
}

// writeDrop prints the outcome of a drop as one JSON line. err is Drop's: the exit status and stderr are not its business.
func writeDrop(out io.Writer, name, msg string, err error, notes []string) error {
	res := dropOut{Name: name, Dropped: err == nil, Lines: []string{}}
	var refused devpod.Refused
	switch {
	case err == nil:
		res.Lines = append(strings.Split(msg, "\n"), notes...)
	case errors.As(err, &refused):
		res.Refused, res.Lines = &refused.Kind, refused.Lines
	default:
		res.Lines = []string{err.Error()}
	}
	return json.NewEncoder(out).Encode(res)
}

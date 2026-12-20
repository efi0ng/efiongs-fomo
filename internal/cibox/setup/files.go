package setup

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
)

// oneLine is text on one line, cut to its last n characters.
func oneLine(text string, n int) string {
	line := strings.Join(strings.Fields(text), " ")
	if len(line) > n {
		line = line[len(line)-n:]
	}
	return line
}

// read is a file's content; found is false for one that is not there. A file that is there and cannot be read is an
// error, never "absent" (a put-back would delete it).
func read(h Host, path string) (data []byte, found bool, err error) {
	data, err = h.Read(path)
	switch {
	case err == nil:
		return data, true, nil
	case errors.Is(err, fs.ErrNotExist):
		return nil, false, nil
	}
	return nil, false, fmt.Errorf("%s is there but cannot be read: %w", path, err)
}

// sh runs a command that must succeed.
func sh(h Host, argv ...string) error {
	code, out := h.Run(argv)
	if code != 0 {
		return fmt.Errorf("%s failed (%d): %s", strings.Join(argv[:min(len(argv), 3)], " "), code, oneLine(out, 300))
	}
	return nil
}

// writeIfChanged writes the file as root when its content differs; true when it did.
func writeIfChanged(h Host, path string, text string, mode fs.FileMode) (bool, error) {
	old, found, err := read(h, path)
	if err != nil {
		return false, err
	}
	if found && string(old) == text {
		return false, nil
	}
	return true, h.Write(path, []byte(text), Spec{Mode: mode})
}

// saved is a file of the put-back list as it was: its content, owner and mode.
type saved struct {
	data         []byte
	owner, group string
	mode         fs.FileMode
}

// fallback is the owner and mode a file of the put-back list is made with, used only when `stat` cannot say.
type fallback struct {
	path, owner string
	mode        fs.FileMode
}

// save is the file as it is now, nil when it is absent.
func save(h Host, f fallback) (*saved, error) {
	data, found, err := read(h, f.path)
	if err != nil || !found {
		return nil, err
	}
	code, text := h.Run([]string{"stat", "-c", "%U:%G %a", f.path})
	if words := strings.Fields(text); code == 0 && len(words) == 2 {
		if user, group, ok := strings.Cut(words[0], ":"); ok {
			if mode, err := strconv.ParseUint(words[1], 8, 32); err == nil {
				return &saved{data, user, group, fs.FileMode(mode)}, nil
			}
		}
	}
	return &saved{data, f.owner, f.owner, f.mode}, nil
}

// restore puts back the files a failed set-up may have replaced, each with the owner and mode it had; a file that did
// not exist is removed. Best effort: the failure being reported is the run's, not this.
func restore(h Host, files []fallback, was []*saved) {
	for i, f := range files {
		now, found, _ := read(h, f.path)
		if (was[i] != nil && found && bytes.Equal(now, was[i].data)) || (was[i] == nil && !found) {
			continue
		}
		if was[i] == nil {
			h.Run([]string{"rm", "-f", f.path})
		} else if err := h.Write(f.path, was[i].data, Spec{Owner: was[i].owner, Group: was[i].group, Mode: was[i].mode}); err != nil {
			h.Say(fmt.Sprintf("provision: could not restore %s: %v", f.path, err))
		}
	}
}

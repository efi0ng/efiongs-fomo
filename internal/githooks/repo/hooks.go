package repo

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/BurntSushi/toml"
)

// The events the Factory places a hook for.
const (
	PreCommit    = "pre-commit"
	CommitMsg    = "commit-msg"
	PrePush      = "pre-push"
	PostCheckout = "post-checkout"
	PostMerge    = "post-merge"
)

// Events are the events in the order their hook files are looked at.
var Events = []string{PreCommit, CommitMsg, PrePush, PostCheckout, PostMerge}

// Marker is how a hook file says it is the Factory's: `hooks on` replaces such a file and no other.
const Marker = "# fomo-hooks: placed by `fomo hooks on`; do not edit."

// ReadHook is the text of the hook file at path, "" when there is none. A file that is not the Factory's is an error.
func ReadHook(path string) (string, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if info.Mode().IsRegular() {
		data, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		if strings.Contains(string(data), "\n"+Marker) {
			return string(data), nil
		}
	}
	return "", fmt.Errorf("%s is in the way: it is not the Factory's hook; move what it does into [hooks] in factory.toml, then remove it", path)
}

// Off says whether git would not run one of the Factory's hooks in the clone: a hook file is not there or is not
// executable, or core.hooksPath points git elsewhere.
func (c Clone) Off() (bool, error) {
	files, err := c.HooksPathFiles()
	if err != nil || len(files) > 0 {
		return len(files) > 0, err
	}
	for _, event := range Events {
		path := filepath.Join(c.HooksDir(), event)
		if have, err := ReadHook(path); have == "" || err != nil {
			return true, nil
		}
		// git skips a hook that is not executable; Windows has no such bit.
		info, err := os.Stat(path)
		if err != nil {
			return false, err
		}
		if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
			return true, nil
		}
	}
	return false, nil
}

// Declared says whether a factory.toml's text has a [hooks] table, which is what asks for the Factory's hooks.
func Declared(text string) (bool, error) {
	var doc map[string]any
	md, err := toml.Decode(text, &doc)
	if err != nil {
		return false, err
	}
	return md.IsDefined("hooks"), nil
}

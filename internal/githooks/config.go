// Package githooks places the Factory's git hooks in a clone and runs them. Every worktree of the clone shares the hook
// files, and each uses the main checkout's launcher and [hooks] table, so an old branch is still checked. The Factory
// knows no project: it scans for secrets, turns its other scans on where the table says, and runs the table's commands.
//
//	[hooks]
//	private_terms = true
//	noreply_identity = true
//	[[hooks.pre_commit]]
//	run = ["program", "{worktree}"]
package githooks

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/planconf"
)

// table is the [hooks] table of the main checkout's factory.toml.
type table struct {
	PrivateTerms    bool   `toml:"private_terms"`
	NoreplyIdentity bool   `toml:"noreply_identity"`
	PreCommit       []step `toml:"pre_commit"`
	CommitMsg       []step `toml:"commit_msg"`
	PrePush         []step `toml:"pre_push"`
}

// step is one command of the project's: an argument list (no shell), run in the worktree.
type step struct {
	Run []string `toml:"run"`
}

// The placeholders each event's steps may use.
var (
	commitPlaceholders  = []string{"main", "worktree"}
	messagePlaceholders = []string{"main", "worktree", "message"}
	pushPlaceholders    = []string{"main", "worktree", "branch", "commit"}
)

const settingsFile = "factory.toml"

// loadTable reads and checks the [hooks] table of the checkout at root. It reads no other table.
func loadTable(root string) (table, error) {
	file := filepath.Join(root, settingsFile)
	var doc struct {
		Hooks *table `toml:"hooks"`
	}
	md, err := toml.DecodeFile(file, &doc)
	if err != nil {
		return table{}, fmt.Errorf("cannot read %s: %w", file, err)
	}
	if doc.Hooks == nil {
		return table{}, fmt.Errorf("%s has no [hooks] table: add one (it may be empty)", file)
	}
	for _, key := range md.Undecoded() {
		if len(key) > 0 && key[0] == "hooks" {
			return table{}, fmt.Errorf("%s: [hooks] has an unknown key %s: remove it", file, key)
		}
	}
	for _, list := range []struct {
		name         string
		steps        []step
		placeholders []string
	}{
		{"pre_commit", doc.Hooks.PreCommit, commitPlaceholders},
		{"commit_msg", doc.Hooks.CommitMsg, messagePlaceholders},
		{"pre_push", doc.Hooks.PrePush, pushPlaceholders},
	} {
		// A mistyped placeholder is refused when the table is read, not at the first event that runs its step.
		known := map[string]string{}
		for _, name := range list.placeholders {
			known[name] = ""
		}
		for i, s := range list.steps {
			if len(s.Run) == 0 || s.Run[0] == "" {
				return table{}, fmt.Errorf("%s: hooks.%s[%d].run is missing: give the command as a list", file, list.name, i)
			}
			if _, err := expand(s, known); err != nil {
				return table{}, fmt.Errorf("%s: hooks.%s[%d].run: %w", file, list.name, i, err)
			}
		}
	}
	return *doc.Hooks, nil
}

// expand puts the values in for a step's placeholders.
func expand(s step, values map[string]string) ([]string, error) {
	e := planconf.Expander{Vars: values}
	argv := make([]string, len(s.Run))
	for i, arg := range s.Run {
		var err error
		if argv[i], err = e.Expand(arg); err != nil {
			return nil, err
		}
	}
	return argv, nil
}

// hasAgents says whether the checkout at root asks for the Factory's package: it has an [agents] table. One with no
// factory.toml asks for nothing.
func hasAgents(root string) (bool, error) {
	file := filepath.Join(root, settingsFile)
	var doc map[string]any
	md, err := toml.DecodeFile(file, &doc)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("cannot read %s: %w", file, err)
	}
	return md.IsDefined("agents"), nil
}

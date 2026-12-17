// Package accounthooks reads the [account] table of a product's factory.toml: the commands the Factory's session
// launcher runs around a session, one per operating system. A product declares what its own agents need in these
// commands; the Factory knows no product by name.
//
//	[account.session_before]
//	linux   = "..."
//	windows = "..."
package accounthooks

import (
	"fmt"
	"os"
	"strings"

	"github.com/BurntSushi/toml"
)

// Names of the hooks a launcher runs.
const (
	SessionBefore = "session_before"
	SessionAfter  = "session_after"
)

// Command is one hook: the text a shell runs on each operating system. Empty: nothing runs there.
type Command struct {
	Linux   string `toml:"linux"`
	Windows string `toml:"windows"`
}

// For is the command for the operating system (runtime.GOOS spelling); macOS runs the Linux command.
func (c Command) For(goos string) string {
	if goos == "windows" {
		return c.Windows
	}
	return c.Linux
}

// Hooks are the [account] table. Setup is accepted so a product can declare it; the session launcher does not read it.
type Hooks struct {
	Setup         Command `toml:"setup"`
	SessionBefore Command `toml:"session_before"`
	SessionAfter  Command `toml:"session_after"`
}

// Named is the hook called name, or an error naming the hooks a launcher runs.
func (h Hooks) Named(name string) (Command, error) {
	switch name {
	case SessionBefore:
		return h.SessionBefore, nil
	case SessionAfter:
		return h.SessionAfter, nil
	}
	return Command{}, fmt.Errorf("the hook is %s or %s, not %q", SessionBefore, SessionAfter, name)
}

// Parse reads the text of a factory.toml. A file with no [account] table has no hooks; a key inside [account] that is not
// a hook, or inside a hook that is not an operating system, is an error naming it. Every other table is not this package's.
func Parse(text string) (Hooks, error) {
	var f struct {
		Account Hooks `toml:"account"`
	}
	meta, err := toml.Decode(text, &f)
	if err != nil {
		return Hooks{}, fmt.Errorf("factory.toml: %w", err)
	}
	for _, key := range meta.Undecoded() {
		if len(key) > 0 && key[0] == "account" {
			return Hooks{}, fmt.Errorf("factory.toml: unknown key %q", strings.Join(key, "."))
		}
	}
	return f.Account, nil
}

// Read is Parse of the file at path.
func Read(path string) (Hooks, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Hooks{}, err
	}
	return Parse(string(data))
}

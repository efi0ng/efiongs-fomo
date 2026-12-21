// Package accounthooks reads the [account] table of a product's factory.toml: the commands the Factory's session
// launcher runs around a session, one per operating system. A product declares what its own agents need in these
// commands; the Factory knows no product by name.
//
//	[account.session_before]
//	linux   = "..."
//	windows = "..."
//
// The same table holds the product's extra folders for the harnesses' allowed lists, one list for each system.
package accounthooks

import (
	"fmt"
	"os"
	"regexp"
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

// Setup is the name of the hook that makes an account or pod ready for the product's agents.
const Setup = "setup"

// Folders are the product's extra allowed folders for each system: absolute paths of that system.
type Folders struct {
	Linux   []string `toml:"linux"`
	Windows []string `toml:"windows"`
}

// For is the folders for the operating system (runtime.GOOS spelling); macOS has the Linux ones.
func (f Folders) For(goos string) []string {
	if goos == "windows" {
		return f.Windows
	}
	return f.Linux
}

// Hooks are the [account] table.
type Hooks struct {
	Setup         Command `toml:"setup"`
	SessionBefore Command `toml:"session_before"`
	SessionAfter  Command `toml:"session_after"`
	Folders       Folders `toml:"folders"`
}

// Named is the hook called name, or an error naming the hooks there are.
func (h Hooks) Named(name string) (Command, error) {
	switch name {
	case Setup:
		return h.Setup, nil
	case SessionBefore:
		return h.SessionBefore, nil
	case SessionAfter:
		return h.SessionAfter, nil
	}
	return Command{}, fmt.Errorf("the hook is %s, %s or %s, not %q", Setup, SessionBefore, SessionAfter, name)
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
	if err := f.Account.Folders.validate(); err != nil {
		return Hooks{}, fmt.Errorf("factory.toml: %w", err)
	}
	return f.Account, nil
}

var (
	linuxFolder = regexp.MustCompile(`^/[^\x00-\x1f]*[^/\x00-\x1f]$`)
	// A drive, then names: none of the characters a command line or a file name cannot hold (a colon after the drive names a
	// stream), and no trailing slash.
	windowsFolder = regexp.MustCompile(`^[A-Za-z]:[\\/][^"%<>|*?:\r\n]*[^"%<>|*?:\r\n\\/]$`)
	dotDot        = regexp.MustCompile(`(^|[\\/])\.\.([\\/]|$)`)
)

// validate refuses a folder that is no absolute plain path of its system, naming it. That a folder is, or holds, the account's
// home folder is only known on the machine, where whoever writes the settings checks it.
func (f Folders) validate() error {
	for system, c := range map[string]struct {
		dirs []string
		re   *regexp.Regexp
	}{"linux": {f.Linux, linuxFolder}, "windows": {f.Windows, windowsFolder}} {
		for _, d := range c.dirs {
			if !c.re.MatchString(d) || dotDot.MatchString(d) {
				return fmt.Errorf("account.folders.%s: %q is not an absolute plain path on %s", system, d, system)
			}
		}
	}
	return nil
}

// Read is Parse of the file at path.
func Read(path string) (Hooks, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Hooks{}, err
	}
	return Parse(string(data))
}

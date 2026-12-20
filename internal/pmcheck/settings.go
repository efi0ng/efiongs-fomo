package pmcheck

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/tomlstrict"
)

// settingsExample is shown with every refusal; its names are made up.
const settingsExample = `login_from = "~/src/widgets"
needs_you  = "~/.config/needs-you/computer.toml"
products   = ["~/src/widgets", "~/src/gadgets"]`

// Settings are the PM's own: what it watches, on this computer.
type Settings struct {
	// Dir holds pm.toml, and page.md and notes.md beside it.
	Dir string
	// File is pm.toml's full path.
	File string
	// Products are the folders of the products' checkouts, absolute.
	Products []string
	// LoginFrom is the checkout whose Linear login is used, absolute.
	LoginFrom string
	// NeedsYou is the Needs you list's own settings file, absolute; "" when the key is absent.
	NeedsYou string
}

// SettingsError is a settings file the check cannot use. It prints nothing of the check and exits 2.
type SettingsError struct {
	File   string
	Reason string
}

func (e *SettingsError) Error() string {
	return fmt.Sprintf("%s\nsettings file: %s\nexample:\n%s", e.Reason, e.File, settingsExample)
}

// settingsDir is ~/.config/efiongs-fomo/pm in the user's home folder on every system, not the system's own
// configuration folder.
func settingsDir(home string) string {
	return filepath.Join(home, ".config", "efiongs-fomo", "pm")
}

type settingsFile struct {
	Products  []string `toml:"products"`
	LoginFrom string   `toml:"login_from"`
	NeedsYou  *string  `toml:"needs_you" optional:"true"`
}

// LoadSettings reads ~/.config/efiongs-fomo/pm/pm.toml. A missing file, an unknown or missing key and a path that is
// not absolute are each a *SettingsError that names the fault.
func LoadSettings(home string) (Settings, error) {
	dir := settingsDir(home)
	file := filepath.Join(dir, "pm.toml")
	refuse := func(format string, args ...any) (Settings, error) {
		return Settings{}, &SettingsError{File: file, Reason: fmt.Sprintf(format, args...)}
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return refuse("there is no settings file")
	}
	if err != nil {
		return refuse("the settings file cannot be read: %v", err)
	}
	var raw settingsFile
	if err := tomlstrict.Decode(string(data), "pm.toml", &raw); err != nil {
		return refuse("%v", err)
	}
	s := Settings{Dir: dir, File: file}
	if len(raw.Products) == 0 {
		return refuse("pm.toml: products is empty")
	}
	for _, p := range raw.Products {
		path, err := absolute(p, home)
		if err != nil {
			return refuse("pm.toml: products: %v", err)
		}
		s.Products = append(s.Products, path)
	}
	if s.LoginFrom, err = absolute(raw.LoginFrom, home); err != nil {
		return refuse("pm.toml: login_from: %v", err)
	}
	if raw.NeedsYou != nil {
		if s.NeedsYou, err = absolute(*raw.NeedsYou, home); err != nil {
			return refuse("pm.toml: needs_you: %v", err)
		}
	}
	return s, nil
}

// absolute is a path as written in the file: ~ is the home folder, either slash works, and a relative path is refused.
func absolute(written, home string) (string, error) {
	p := strings.ReplaceAll(written, `\`, "/")
	if p == "~" || strings.HasPrefix(p, "~/") {
		p = home + p[1:]
	}
	p = filepath.Clean(filepath.FromSlash(p))
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("%q is not an absolute path (start it with ~ or a full path)", written)
	}
	return p, nil
}

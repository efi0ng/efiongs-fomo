// Package fmplace is where the Floor manager (today the PM) lives on a machine: the folder its session starts in, with
// its settings (pm.toml, page.md, notes.md), its own identity in a `.env` and, once set up, its placed skills.
package fmplace

import "path/filepath"

// Dir is ~/.config/efiongs-fomo/pm in the user's home folder on every system, not the system's own configuration folder
// and not the Factory's machine folder (machinedir): the place is no folder of secrets, and its name stays until the
// Floor manager's rename.
func Dir(home string) string {
	return filepath.Join(home, ".config", "efiongs-fomo", "pm")
}

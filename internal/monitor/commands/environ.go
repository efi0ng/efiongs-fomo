package commands

import (
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// BoxEnviron is environ without FOMO_IDENTITY, SECRETS_FILES and SETTINGS_FILE, for a command run from the box file's folder: that
// folder's .env names the identity, and whatever the Monitor inherited is another's. On Windows the names match in any case. It is never
// nil, which a started command would read as "inherit the environment as it is".
func BoxEnviron(environ []string, goos string) []string {
	removed := []string{secretfile.IdentityKey, secretfile.SecretsPointer, secretfile.SettingsPointer}
	out := make([]string, 0, len(environ))
	for _, entry := range environ {
		if name, _, _ := strings.Cut(entry, "="); !slices.Contains(removed, machinedir.Fold(goos, name)) {
			out = append(out, entry)
		}
	}
	return out
}

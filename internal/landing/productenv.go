package landing

import (
	"path/filepath"
	"slices"
	"strings"
)

// loginSettings start the names of the settings that hold or name a login of the job.
var loginSettings = []string{"LANDING_", "CISTORE_", "POD_POOL_", "SECRETS_FILES=", "SETTINGS_FILE="}

// WithoutLogins is environ as a product's commands get it on a product box: without the settings that name the job's
// logins, and without any whose value names a folder one of files is in. A product's code runs as the job's user
// there, so what is kept from it is the environment, not the files.
func WithoutLogins(environ []string, files ...string) []string {
	var folders []string
	for _, f := range files {
		if dir := filepath.Dir(f); f != "" && dir != "." && dir != string(filepath.Separator) {
			folders = append(folders, dir)
		}
	}
	out := []string{} // never nil, which a command takes as this process's own environment
	for _, kv := range environ {
		_, value, _ := strings.Cut(kv, "=")
		named := slices.ContainsFunc(loginSettings, func(prefix string) bool { return strings.HasPrefix(kv, prefix) }) ||
			slices.ContainsFunc(folders, func(dir string) bool { return strings.Contains(value, dir) })
		if !named {
			out = append(out, kv)
		}
	}
	return out
}

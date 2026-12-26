package landing

import (
	"path/filepath"
	"slices"
	"strings"
)

// loginSettings start the names of the settings that hold or name a login of the job.
var loginSettings = []string{"LANDING_", "CISTORE_", "POD_POOL_"}

// WithoutLogins is environ as a product's commands get it on a product box: without the settings that name the job's
// logins, and without any whose value names a folder one of files is in. A folder that also holds clone, the product's
// clone, is no login folder (the job user's home, where its secrets file is): there only the file's own path counts, so
// HOME and what else names a place below it are kept. A product's code runs as the job's user there, so what is kept
// from it is the environment, not the files. keep names the box's own settings that the job reads, which are no logins
// whatever their names begin with.
func WithoutLogins(environ []string, clone string, keep []string, files ...string) []string {
	var folders []string
	for _, f := range files {
		dir := filepath.Dir(f)
		if f == "" {
			continue
		}
		if rel, err := filepath.Rel(dir, clone); clone != "" && err == nil && filepath.IsLocal(rel) {
			dir = filepath.Clean(f)
		}
		if dir != "." && dir != string(filepath.Separator) {
			folders = append(folders, dir)
		}
	}
	out := []string{} // never nil, which a command takes as this process's own environment
	for _, kv := range environ {
		name, value, _ := strings.Cut(kv, "=")
		if slices.Contains(keep, name) {
			out = append(out, kv)
			continue
		}
		named := slices.ContainsFunc(loginSettings, func(prefix string) bool { return strings.HasPrefix(kv, prefix) }) ||
			slices.ContainsFunc(folders, func(dir string) bool { return strings.Contains(value, dir) })
		if !named {
			out = append(out, kv)
		}
	}
	return out
}

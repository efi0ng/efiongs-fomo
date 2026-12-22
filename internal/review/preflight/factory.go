package preflight

import (
	"context"
	"os"
	"path/filepath"

	"github.com/efi0ng/efiongs-fomo/internal/review/config"
)

// FactorySource is where a config takes the bots it leaves out from: file when given (the default branch's factory.toml a
// caller has already fetched), else origin/<base_branch>:factory.toml of the config's repository. The working tree's own
// factory.toml is never read, so a branch cannot change who counts. Outside a repository, or with no such file, the source
// gives "" and the config's own validation names what is missing.
func FactorySource(ctx context.Context, configPath, file string) config.Source {
	return func(base string) (string, error) {
		if file != "" {
			text, err := os.ReadFile(file)
			return string(text), err
		}
		abs, err := filepath.Abs(configPath)
		if err != nil {
			return "", nil
		}
		text, err := git(ctx, filepath.Dir(abs), "show", "origin/"+base+":factory.toml")
		if err != nil {
			return "", nil
		}
		return text, nil
	}
}

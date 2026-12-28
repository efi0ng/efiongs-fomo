package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/efi0ng/efiongs-fomo/internal/githooks/repo"
	"github.com/efi0ng/efiongs-fomo/internal/launcher"
)

// sayHooksOff prints one line when the project's settings ask for the Factory's git hooks and the clone's are off.
// `install` turns nothing on: the clones of the product box, the landing pods and the caretaker must get no hooks. Its
// line starts with neither "warning: " nor "note: ", which a set-up relays, since the set-up turns the hooks on next.
// A folder that is no git repository has no hooks to speak of.
func sayHooksOff(root, settings string, out io.Writer) {
	text, err := os.ReadFile(settings)
	if err != nil {
		return
	}
	if declared, err := repo.Declared(string(text)); err != nil || !declared {
		return
	}
	clone, err := repo.Locate(root)
	if err != nil {
		return
	}
	if off, err := clone.Off(); err == nil && off {
		fmt.Fprintf(out, "hooks: off in this clone, though factory.toml has a [hooks] table; turn them on with: \"%s\" hooks on \"%s\"\n",
			filepath.Join(clone.Main, launcher.BinDir, "fomo"), clone.Main)
	}
}

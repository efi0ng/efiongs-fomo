//go:build !windows

package window

import (
	"fmt"
	"runtime"

	"github.com/efi0ng/efiongs-fomo/command"
)

// OpenBrowser opens an address in the default browser: `open` on a Mac, run without a shell; the window calls it only for an
// address its own model gave. Linux has no window, so it has nothing to open from.
func OpenBrowser(url string) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("no window to open %s from on %s", url, runtime.GOOS)
	}
	return command.New("open", url).Start()
}

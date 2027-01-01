// Command install puts the pinned sops in this user's cache, where the tests look for it: the check workflow's step.
package main

import (
	"fmt"
	"os"
	"runtime"

	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/sops"
)

func main() {
	path, err := sops.Install(machinedir.Current(), runtime.GOARCH, launcher.HTTPFetch)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println(path)
}

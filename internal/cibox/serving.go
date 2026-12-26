package cibox

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

// A trial of a box file that serves (`start --serve`) is given what the live boxes are and lands as they do, under a
// trial's names. Two marks say so: one on the box, which its set-ups read, and one in the trial's own folder of this
// computer, which the commands that change or end it read, so they need no call to the box.

// ServingMark is the box's: root's.
var ServingMark = path.Join(path.Dir(machinedir.LinuxMachineHostFile()), "serving-trial")

const servingFile = "serving"

// MarkServing writes this computer's mark in the trial's folder, or takes an earlier trial's of that name away.
func MarkServing(folder string, serves bool) error {
	file := filepath.Join(folder, servingFile)
	if serves {
		return privatefile.Write(file, []byte("this trial serves: its daemon lands and reviews\n"))
	}
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Serves is whether this computer started the trial of that folder to serve.
func Serves(folder string) bool {
	_, err := os.Stat(filepath.Join(folder, servingFile))
	return err == nil
}

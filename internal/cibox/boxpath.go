package cibox

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/launcher"
	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/tomlstrict"
)

// BoxCopy is the box file on a central Droplet: root's alone, in the Factory's machine folder, out of the daemon user's reach.
var BoxCopy = path.Join(path.Dir(machinedir.LinuxMachineHostFile()), "box.toml")

// ProductLogins is the folder of a central Droplet that keeps each product box's logins, one folder each, beside the box
// file and root's as it is: a product box's start reads its own over ssh.
var ProductLogins = path.Join(path.Dir(machinedir.LinuxMachineHostFile()), "product-logins")

// MachineFile is this computer's ci-box file, which names the box file: beside the dev pod's machine file.
func MachineFile() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "efiongs-fomo", "ci-box.toml"), nil
}

// BoxFilePath is the box file a command takes: given, else the one the machine file names. "" is none.
func BoxFilePath(given string) (string, error) {
	if given != "" {
		return given, nil
	}
	machine, err := MachineFile()
	if err != nil {
		return "", nil // no config folder: this computer has no machine file
	}
	data, err := os.ReadFile(machine)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("%s cannot be read: %w", machine, err)
	}
	var doc struct {
		BoxFile string `toml:"box_file"`
	}
	if err := tomlstrict.Decode(string(data), machine, &doc); err != nil {
		return "", err
	}
	file := doc.BoxFile
	if rest, ok := strings.CutPrefix(file, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("%s: box_file starts with ~ and there is no home folder", machine)
		}
		file = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(file) {
		return "", fmt.Errorf("%s: box_file %q must be an absolute path (or start with ~/)", machine, doc.BoxFile)
	}
	return file, nil
}

// Open is the box a command works on, from the box file BoxFilePath gives: with none, a refusal that says how to name
// one, before anything is read or called. The box's root is the absolute folder of that file, whose pin names the
// Factory's programs and whose .env names this computer's files, whatever folder the command runs in.
func Open(given string) (*Box, error) {
	file, err := BoxFilePath(given)
	if err != nil {
		return nil, err
	}
	if file == "" {
		machine, err := MachineFile()
		if err != nil {
			machine = "this computer's ci-box.toml"
		}
		return nil, fmt.Errorf("no box file: give --box, or name it as box_file in %s", machine)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("the box file %s cannot be read: %w", file, err)
	}
	abs, err := filepath.Abs(file)
	if err != nil {
		return nil, fmt.Errorf("the box file %s has no absolute path: %w", file, err)
	}
	return CentralBox(string(data), file, filepath.Dir(abs))
}

// RequirePin refuses a box's root that holds no pin it can read: the pin names the release of every Factory program a
// command fetches. A file whose content is unusable is left to whatever reads it.
func RequirePin(root string) error {
	pin := filepath.Join(root, filepath.FromSlash(launcher.PinFile))
	// Looked at before it is opened: opening a pipe would wait for a writer.
	if info, err := os.Stat(pin); err == nil && info.Mode().IsRegular() {
		if f, err := os.Open(pin); err == nil {
			return f.Close()
		}
	}
	return fmt.Errorf("no Factory pin in %s: run `fomo-agents install` there", root)
}

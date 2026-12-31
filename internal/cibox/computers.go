package cibox

import (
	"path"

	"github.com/efi0ng/efiongs-fomo/internal/computers"
	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
)

// ComputersCopy is the list of computers on a central Droplet, beside its copy of the box file: a file of its own, so an
// older set-up, which reads the box file strictly, is not stopped by it.
var ComputersCopy = path.Join(path.Dir(machinedir.LinuxMachineHostFile()), computers.FileName)

// PoolKeys are the ssh keys the pool puts on its pods, from those it has and the list: the first, which every computer
// shares, then each listed computer's. With no list they stay as they are.
func PoolKeys(old []string, list computers.List) []string {
	if len(list) == 0 || len(old) == 0 {
		return old
	}
	return append([]string{old[0]}, list.SSHKeys()...)
}

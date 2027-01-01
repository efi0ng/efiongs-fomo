package cibox

import (
	"crypto/sha256"
	"encoding/hex"
	"path"
	"slices"
	"strings"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/remote"
	"github.com/efi0ng/efiongs-fomo/internal/computers"
	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
)

// ComputersCopy is the list of computers on a central Droplet, beside its copy of the box file: a file of its own, so an
// older set-up, which reads the box file strictly, is not stopped by it.
var ComputersCopy = path.Join(path.Dir(machinedir.LinuxMachineHostFile()), computers.FileName)

// Digest is how a push and the server name a list they both hold: the sha-256 of its text, of no text where there is none.
func Digest(text []byte) string {
	sum := sha256.Sum256(text)
	return hex.EncodeToString(sum[:])
}

// PushLock is the file on a central Droplet that whatever runs under Locked holds: a push, or what releases the landing
// daemon. PushBusy is how Locked ends when another holds it.
const (
	PushLock = "/run/ci-box-push.lock"
	PushBusy = 75
)

// ComputersLine is the shell that runs `ci-box computers <verb>` on a central Droplet, one at a time: the kernel drops the
// lock with its holder, so a killed push leaves none behind. A push never ends another's hold, as each needs the lock.
func (b *Box) ComputersLine(verb string) string {
	line := "if [ -x " + remote.Quote(TrialProgram) + " ]; then exec " + remote.Quote(TrialProgram) + " computers " + verb +
		"; fi; cd " + remote.Quote(b.Folders.App) + " && exec .fomo-bin/fomo ci-box computers " + verb
	return "exec flock -n -E 75 " + PushLock + " sh -c " + remote.Quote(line)
}

// PoolKeys are the ssh keys the pool puts on its pods: those it has, less the keys of the computers the box listed before
// (had), then each listed computer's. A key that no list put there stays.
func PoolKeys(old []string, had, list computers.List) []string {
	keyOf := func(line string) string {
		if f := strings.Fields(line); len(f) > 1 {
			return f[1]
		}
		return line
	}
	var listed []string
	for _, k := range append(had.SSHKeys(), list.SSHKeys()...) {
		listed = append(listed, keyOf(k))
	}
	var keys []string
	for _, k := range old {
		if !slices.Contains(listed, keyOf(k)) {
			keys = append(keys, k)
		}
	}
	return append(keys, list.SSHKeys()...)
}

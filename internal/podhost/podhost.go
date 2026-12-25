// Package podhost makes a pod a Factory host: the machine-wide host file, written as root before any product script runs, so the
// product's own `fomo-agents install` there takes the Factory's choice whichever user runs it.
package podhost

import (
	"path"

	"github.com/efi0ng/efiongs-fomo/internal/agentconf"
	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/podssh"
)

// Command is the shell command that writes the file (its text is the command's input), whole, mode 644: a pod the daemon rents
// is given its own release as pkg; any other pod has no package line and takes the Factory's range. An unreadable pkg is refused.
// file is the machine-wide place; "" is the Factory's own (a test gives another, so that a real shell stands in for the pod).
func Command(file, pkg string) (command string, text []byte, err error) {
	t, err := agentconf.Host{Package: pkg}.Text()
	if err != nil {
		return "", nil, err
	}
	if file == "" {
		file = machinedir.LinuxMachineHostFile()
	}
	tmp := file + ".new"
	return "umask 022 && mkdir -p " + podssh.Quote(path.Dir(file)) + " && cat > " + podssh.Quote(tmp) + " && chmod 644 " + podssh.Quote(tmp) + " && mv -f " + podssh.Quote(tmp) + " " + podssh.Quote(file), []byte(t), nil
}

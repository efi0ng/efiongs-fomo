//go:build windows

package update

import (
	"os"
	"path/filepath"

	"github.com/efi0ng/efiongs-fomo/command"
)

// SystemEntry is the Start menu entry: a shortcut in the user's Programs folder, made through the shell's own shortcut object (PowerShell is
// on every Windows). The two paths go in the environment, never into the script text.
func SystemEntry() Entry {
	return Entry{
		Path: func() (string, bool) {
			dir := os.Getenv("APPDATA")
			if dir == "" {
				return "", false
			}
			return filepath.Join(dir, "Microsoft", "Windows", "Start Menu", "Programs", "Factory Monitor.lnk"), true
		},
		Make: func(path, exe string) error {
			script := "$s=(New-Object -ComObject WScript.Shell).CreateShortcut($env:MONITOR_LINK);$s.TargetPath=$env:MONITOR_EXE;$s.WorkingDirectory=Split-Path $env:MONITOR_EXE;$s.Save()"
			cmd := command.New("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
			cmd.Env = append(os.Environ(), "MONITOR_LINK="+path, "MONITOR_EXE="+exe)
			if out, err := cmd.CombinedOutput(); err != nil {
				return &entryError{err, string(out)}
			}
			return nil
		},
	}
}

type entryError struct {
	err error
	out string
}

func (e *entryError) Error() string { return e.err.Error() + ": " + e.out }

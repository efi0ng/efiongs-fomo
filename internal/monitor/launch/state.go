package launch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/model"
	"github.com/efi0ng/efiongs-fomo/internal/monitor/rotatelog"
	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
)

// stateFolderName is the Monitor's own folder: its window's place, its two switches, its logs and the web view's profile.
const stateFolderName = "efiongs-fomo-monitor"

const (
	logMaxBytes = 256 * 1024 // the most a log holds; then it shifts to an older file
	logBackups  = 2
)

// StateDir is the Monitor's state folder, `state/monitor` in the Factory's machine folder, which is in the user's local folder on
// Windows (the web view's profile is not for roaming); the older folder beside it is used while it exists and the new one does not.
// A folder that cannot be found is the temporary one.
func StateDir() string {
	dir, err := machinedir.Current().State("monitor")
	if err != nil {
		return filepath.Join(os.TempDir(), stateFolderName)
	}
	return machinedir.Prefer(dir, oldStateDir())
}

// oldStateDir is where the Monitor's state was before the Factory had one machine folder; "" when this system has none.
func oldStateDir() string {
	base, err := os.UserConfigDir()
	if runtime.GOOS == "windows" {
		base, err = os.UserCacheDir()
	}
	if err != nil || base == "" {
		return ""
	}
	return filepath.Join(base, stateFolderName)
}

// logLine appends one line to the Monitor's own log, logs/monitor.log in its state folder, which rotates at 256 KB and keeps two older
// files; a log that cannot be written never stops the window. Nothing secret is ever given to it.
func logLine(dir, line string) {
	rotatelog.Open(filepath.Join(dir, "logs", "monitor.log"), logMaxBytes, logBackups).Line(line)
}

func switchesPath(dir string) string { return filepath.Join(dir, "switches.json") }

// LoadSwitches reads the two switches; a missing, unreadable or damaged file, or a field it lacks, reads as the defaults: updates on and
// the paid key off (the paid key is never used without the owner's word).
func LoadSwitches(dir string) model.Switches {
	s := model.DefaultSwitches()
	data, err := os.ReadFile(switchesPath(dir))
	if err != nil || json.Unmarshal(data, &s) != nil {
		return model.DefaultSwitches()
	}
	return s
}

// SaveSwitches saves both switches, readable by the user alone.
func SaveSwitches(dir string, s model.Switches) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return privatefile.Write(switchesPath(dir), data)
}

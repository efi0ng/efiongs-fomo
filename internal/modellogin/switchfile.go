package modellogin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
)

// SwitchFile keeps the last value of the Monitor's paid-key switch this machine received: the switch and the time, never
// a token, in a small file so a new `review` process still has it. A machine that never received one counts as off.
type SwitchFile struct{ Path string }

// DefaultSwitchFile is the file in the Factory's state folder; without one the switch is never kept. An older file in the
// cache folder is not read: a missing file counts as off, the safe side.
func DefaultSwitchFile() SwitchFile {
	dir, err := machinedir.Current().State("")
	if err != nil {
		return SwitchFile{}
	}
	return SwitchFile{Path: filepath.Join(dir, "model-login-switch.json")}
}

type switchRecord struct {
	UsePaidKey bool      `json:"use_paid_key"`
	At         time.Time `json:"at"`
}

// Load is the last switch value received; false when none was or the file is damaged.
func (f SwitchFile) Load() bool {
	data, err := os.ReadFile(f.Path)
	if err != nil || f.Path == "" {
		return false
	}
	var r switchRecord
	return json.Unmarshal(data, &r) == nil && r.UsePaidKey
}

// Save keeps the value (a temporary file beside it, then a rename).
func (f SwitchFile) Save(on bool) error {
	if f.Path == "" {
		return os.ErrNotExist
	}
	data, err := json.Marshal(switchRecord{UsePaidKey: on, At: time.Now().UTC()})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(f.Path), "switch-*.tmp")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		os.Remove(tmp.Name())
		return werr
	}
	if err := os.Rename(tmp.Name(), f.Path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

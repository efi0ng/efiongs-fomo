//go:build darwin

package progresslog

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
)

// SystemTable asks ps (lstart is five words: weekday, month, day, time, year).
func SystemTable() ProcTable {
	return func(pid int) (Proc, bool) {
		out, err := command.New("ps", "-o", "ppid=,lstart=,comm=", "-p", strconv.Itoa(pid)).Output()
		fields := strings.Fields(string(out))
		if err != nil || len(fields) < 7 {
			return Proc{}, false
		}
		parent, err := strconv.Atoi(fields[0])
		name := filepath.Base(strings.Join(fields[6:], " "))
		return Proc{Parent: parent, Name: name, Start: strings.Join(fields[1:6], " ")}, err == nil
	}
}

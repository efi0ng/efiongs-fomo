//go:build linux

package progresslog

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// SystemTable reads /proc: the parent, the name and the start time (in clock ticks since boot).
func SystemTable() ProcTable {
	return func(pid int) (Proc, bool) {
		data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
		if err != nil {
			return Proc{}, false
		}
		text := string(data)
		open, shut := strings.IndexByte(text, '('), strings.LastIndexByte(text, ')') // the name is in brackets and may hold spaces
		if open < 0 || shut < open {
			return Proc{}, false
		}
		rest := strings.Fields(text[shut+1:])
		if len(rest) < 20 {
			return Proc{}, false
		}
		parent, err := strconv.Atoi(rest[1])
		return Proc{Parent: parent, Name: text[open+1 : shut], Start: rest[19]}, err == nil
	}
}

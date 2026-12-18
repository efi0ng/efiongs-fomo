//go:build windows

package local

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// below lists the processes started under pid, nearest first. Windows cannot replace a process, so a launcher stays
// in the foreground with the harness below it.
func below(pid int) []int {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	children := map[uint32][]uint32{}
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if e.ProcessID != e.ParentProcessID { // process 0 is its own parent
			children[e.ParentProcessID] = append(children[e.ParentProcessID], e.ProcessID)
		}
	}
	var out []int
	for level := []uint32{uint32(pid)}; len(level) > 0; {
		var next []uint32
		for _, parent := range level {
			since, ok := started(parent)
			if !ok {
				continue
			}
			for _, child := range children[parent] {
				// An older "child" was started by an ended process whose id this parent now has.
				if at, ok := started(child); ok && at >= since {
					next = append(next, child)
					out = append(out, int(child))
				}
			}
		}
		level = next
	}
	return out
}

// started is when a process of this user began, in 100 ns units.
func started(pid uint32) (int64, bool) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, false
	}
	defer windows.CloseHandle(h)
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(h, &created, &exited, &kernel, &user); err != nil {
		return 0, false
	}
	return int64(created.HighDateTime)<<32 | int64(created.LowDateTime), true
}

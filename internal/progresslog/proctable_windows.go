//go:build windows

package progresslog

import (
	"strconv"
	"unsafe"

	"golang.org/x/sys/windows"
)

// SystemTable is a Toolhelp snapshot taken once, and GetProcessTimes for the start (no WMI: some accounts are refused it).
func SystemTable() ProcTable {
	rows := map[int]Proc{}
	if snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0); err == nil {
		defer windows.CloseHandle(snap)
		e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
		for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
			rows[int(e.ProcessID)] = Proc{Parent: int(e.ParentProcessID), Name: windows.UTF16ToString(e.ExeFile[:])}
		}
	}
	return func(pid int) (Proc, bool) {
		row, ok := rows[pid]
		if !ok {
			return Proc{}, false
		}
		row.Start = started(uint32(pid))
		return row, true
	}
}

func started(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	var created, exited, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &created, &exited, &kernel, &user) != nil {
		return ""
	}
	return strconv.FormatInt(int64(created.HighDateTime)<<32|int64(created.LowDateTime), 10)
}

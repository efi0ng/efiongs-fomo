//go:build windows

package jobs

import (
	"os/exec"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// jobObject holds a job's processes: every process one starts joins it, and ending the object ends them all.
type jobObject struct {
	once   sync.Once
	handle windows.Handle
	pid    uint32
}

// startTree starts cmd (made by the command starter) as the leader of a new process group and puts it in a job object that
// kills its members when the service lets go of it. hide gives it a console of its own that shows no window even when this
// process has one (never DETACHED_PROCESS: every console program that process ran would open a visible window). The flags
// are added to the starter's, never replacing them.
func startTree(cmd *exec.Cmd, hide bool) (tree, error) {
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NEW_PROCESS_GROUP
	if hide {
		cmd.SysProcAttr.CreationFlags |= windows.CREATE_NO_WINDOW
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	handle, err := newJobObject(uint32(cmd.Process.Pid))
	if err != nil {
		_ = cmd.Process.Kill()
		return nil, err
	}
	return &jobObject{handle: handle, pid: uint32(cmd.Process.Pid)}, nil
}

// The object lets a member ask to leave it (CREATE_BREAKAWAY_FROM_JOB): the Monitor's update starts its new window that way, so the window does not
// end with the command that started it. A process that does not ask stays in.
func newJobObject(pid uint32) (windows.Handle, error) {
	handle, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK},
	}
	if _, err := windows.SetInformationJobObject(handle, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		_ = windows.CloseHandle(handle)
		return 0, err
	}
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		_ = windows.CloseHandle(handle)
		return 0, err
	}
	defer windows.CloseHandle(process)
	if err := windows.AssignProcessToJobObject(handle, process); err != nil {
		_ = windows.CloseHandle(handle)
		return 0, err
	}
	return handle, nil
}

// interrupt sends Ctrl-Break to the job's process group, the nearest to SIGINT Windows has. It reaches only a job that
// shares the service's console; under a service with none it fails, and the job ends at the kill after the grace time.
func (j *jobObject) interrupt() error {
	return windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, j.pid)
}

// kill ends the job object, and with it every process in it, children included. The object's handle is closed with it.
func (j *jobObject) kill() error {
	var err error
	j.once.Do(func() {
		err = windows.TerminateJobObject(j.handle, 1)
		_ = windows.CloseHandle(j.handle)
	})
	return err
}

// alive is whether a process with this id exists and has not ended.
func alive(pid int) bool {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(process)
	var code uint32
	return windows.GetExitCodeProcess(process, &code) == nil && code == 259 // STILL_ACTIVE
}

// adopt is never possible here: a job's object kills its processes when the service lets go of it (the service ending
// included), so a process alive under a recorded pid after a restart is another one that has the pid now.
func adopt(pid int) (tree, bool) { return nil, false }

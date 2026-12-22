package jobs

import "os/exec"

// tree is a started job's processes: the job and everything it started. Starting one is platform code
// (proc_unix.go, proc_windows.go).
type tree interface {
	// interrupt asks the processes to end, so a job can release what it holds (a paid pod, a lock).
	interrupt() error
	// kill ends every process of the tree at once.
	kill() error
}

// Started is a command started as a tree by StartHidden: the command and everything it starts.
type Started struct{ t tree }

// StartHidden starts cmd (made by the command starter) as the head of a tree of its own, on Windows with a hidden console of its own, and returns what ends the tree:
// on Windows the job object that holds the command and what it starts, elsewhere the command's process group.
func StartHidden(cmd *exec.Cmd) (Started, error) {
	t, err := startTree(cmd, true)
	return Started{t}, err
}

// Kill ends the command and everything it started.
func (s Started) Kill() error { return s.t.kill() }

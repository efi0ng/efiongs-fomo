// Package setup is the Droplet's one-shot set-up, run as root from the release's own copy: it brings the box to the
// state that release asks for, and running it again changes nothing. Every effect on the host (a file written with its
// owner and mode, a command, a download) goes through Host and Fetcher, so a test fakes and records them.
//
// What it does, in order: the users; the files a failed set-up puts back, read before anything changes; the pinned
// programs; the pool's limits and the files of the log store, the job service and the needs-you service; the sudo rule;
// the git settings; every file's owner and mode; the service files, written last. A failure puts back the files of the
// set-up's put-back list, with their owner and mode. The swap file is said and never fatal.
package setup

import (
	"io/fs"
	"time"
)

// Spec is how a file is written: its owner, group and mode. An empty owner is the process's own (root's).
type Spec struct {
	Owner, Group string
	Mode         fs.FileMode
	// Was, when set, is the file as the caller read it: if the file differs when the replacing is due, nothing is
	// replaced and Write fails.
	Was *[]byte
}

// Host is the box the set-up runs on.
type Host interface {
	// Run runs a command and returns its exit status and both output streams; a program that is not there is 127.
	Run(argv []string) (code int, output string)
	// RunWithin is Run with its own time limit: a command that overruns is killed and is 124.
	RunWithin(argv []string, limit time.Duration) (code int, output string)
	// Read is a file's content; an absent file is an error that is fs.ErrNotExist. Any other error means the file is
	// there and cannot be read.
	Read(path string) ([]byte, error)
	// Write replaces the file whole and atomically (staged beside it with its final mode, renamed over it), making
	// its folder when missing.
	Write(path string, data []byte, spec Spec) error
	// Say prints one line of the set-up's own output, which never holds a value.
	Say(line string)
	Sleep(d time.Duration)
	// Now is the clock the parts with a time limit keep.
	Now() time.Time
}

// Fetcher is where the pinned programs come from.
type Fetcher interface {
	// Program is the pinned program's bytes, checked against the release's pin before it is returned; any error
	// means it could not be had.
	Program(name string) ([]byte, error)
	// Nats is the nats-server archive; the caller checks it.
	Nats() ([]byte, error)
	// Caddy is the pages server's archive; the caller checks it.
	Caddy() ([]byte, error)
}

package setup

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
)

// runLimit is the longest any one command of the set-up may take (the packages and pip are the project script's).
const runLimit = 15 * time.Minute

// Root is the real box: its own files, commands and output.
type Root struct{ Out io.Writer }

// Run runs argv with no shell.
func (r Root) Run(argv []string) (int, string) { return r.RunWithin(argv, runLimit) }

// RunWithin runs argv with no shell; one that overruns the limit is killed and is 124.
func (Root) RunWithin(argv []string, limit time.Duration) (int, string) {
	cmd := command.New(argv[0], argv[1:]...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		return 127, err.Error()
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var err error
	select {
	case err = <-done:
	case <-time.After(limit):
		_ = cmd.Process.Kill()
		<-done
		return 124, out.String()
	}
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, out.String()
	case errors.As(err, &exit):
		return exit.ExitCode(), out.String()
	}
	return 1, out.String()
}

// Read is the file's content.
func (Root) Read(path string) ([]byte, error) { return os.ReadFile(path) }

// Write stages the file beside its place with its final mode (so a key is never readable by others, not even
// staged), gives it its owner, checks Was just before the rename, and renames it over the old file.
func (Root) Write(path string, data []byte, spec Spec) (err error) {
	dirMode := fs.FileMode(0o700)
	if spec.Mode&0o077 != 0 {
		dirMode = 0o755
	}
	if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
		return err
	}
	staged := path + ".new"
	_ = os.Remove(staged) // a leftover would keep its own, wider mode
	f, err := os.OpenFile(staged, os.O_WRONLY|os.O_CREATE|os.O_EXCL, spec.Mode)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(staged)
		}
	}()
	_, werr := f.Write(data)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		return werr
	}
	if err = os.Chmod(staged, spec.Mode); err != nil { // the umask only narrows the creation mode
		return err
	}
	if spec.Owner != "" {
		if err = chown(staged, spec.Owner, spec.Group); err != nil {
			return err
		}
	}
	if spec.Was != nil {
		now, rerr := os.ReadFile(path)
		if rerr != nil && !errors.Is(rerr, fs.ErrNotExist) || !bytes.Equal(now, *spec.Was) {
			return fmt.Errorf("%s changed since it was read; nothing written", path)
		}
	}
	return os.Rename(staged, path)
}

func chown(path, owner, group string) error {
	if group == "" {
		group = owner
	}
	u, err := user.Lookup(owner)
	if err != nil {
		return err
	}
	g, err := user.LookupGroup(group)
	if err != nil {
		return err
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(g.Gid)
	return os.Chown(path, uid, gid)
}

// Say prints the line.
func (r Root) Say(line string) { fmt.Fprintln(r.Out, line) }

// Sleep waits.
func (Root) Sleep(d time.Duration) { time.Sleep(d) }

// Now is the clock.
func (Root) Now() time.Time { return time.Now() }

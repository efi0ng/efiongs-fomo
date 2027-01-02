// Package remote reaches the box: commands and files over ssh, with this computer's own `ssh` program, as root, over
// Tailscale SSH (no key of ours; the tailnet's rules decide, and the tailnet says who is at the address).
//
// No secret is ever in a command line: a file's content goes through ssh's input. An error names the operation and the
// exit status, never the output; the output comes back beside it for the caller that may show it.
package remote

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"

	"path/filepath"
	"strings"
	"time"

	starter "github.com/efi0ng/efiongs-fomo/command"
	"github.com/efi0ng/efiongs-fomo/internal/privatefile"
	"github.com/efi0ng/efiongs-fomo/internal/sshopt"
)

// ChangedExit is the exit status of an atomic write that found the file no longer what it was made from.
const ChangedExit = 3

// ErrChanged says a write found the file on the box changed since it was read: nothing was written.
var ErrChanged = errors.New("the file on the box changed since it was read")

// Result is what a command ended with. Output is both streams, in no particular order.
type Result struct {
	Code   int
	Output string
}

// Runner runs one command on the box at ip as root, with stdin for its input. A command that could not be run at all
// (no ssh, no answer, past the limit) is an error; one that ran and failed is a Result with its code.
type Runner interface {
	Run(ctx context.Context, ip, command string, stdin []byte, limit time.Duration) (Result, error)
}

// SSH is the computer's own `ssh` program.
type SSH struct {
	// Program is `ssh` unless given.
	Program string
	// KnownHosts is a file the host key is written to and never trusted from: the tailnet already says who is at the address.
	KnownHosts string
}

// KnownHostsPath is a file of our own in the temporary folder (Git's ssh on Windows takes "nul" as a file name and
// writes one in the current folder, so os.DevNull is not used).
func KnownHostsPath() string { return filepath.Join(os.TempDir(), "ci-box-known_hosts") }

// Args is ssh's argument list for a command: the command is one argument and holds no secret.
func (s SSH) Args(ip, command string) []string {
	known := s.KnownHosts
	if known == "" {
		known = KnownHostsPath()
	}
	return []string{"-o", "StrictHostKeyChecking=no", "-o", sshopt.KnownHosts(filepath.ToSlash(known)), "-o", "LogLevel=ERROR",
		"-o", "BatchMode=yes", "-o", "ConnectTimeout=15", "root@" + ip, command}
}

// Run runs the command. Its input and output are bytes both ways, so a key's newlines stay newlines on Windows.
func (s SSH) Run(ctx context.Context, ip, command string, stdin []byte, limit time.Duration) (Result, error) {
	program := s.Program
	if program == "" {
		program = "ssh"
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := starter.Context(ctx, program, s.Args(ip, command)...)
	cmd.Stdin = bytes.NewReader(stdin)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return Result{Output: out.String()}, nil
	case ctx.Err() != nil: // before the exit status: on Windows a killed ssh ends with 1, which reads as the box's answer
		return Result{}, fmt.Errorf("ssh did not finish within %s", limit)
	case errors.As(err, &exit):
		return Result{Code: exit.ExitCode(), Output: out.String()}, nil
	}
	return Result{}, errors.New("ssh could not be run")
}

// Quote is a word for a POSIX shell: single-quoted, with each single quote closed, escaped and opened again.
func Quote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789@%+=:,./-_") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

// Failure is a command that ran and ended with a code that is not 0: the operation and the code, not the output.
type Failure struct {
	Op   string
	Code int
}

func (f *Failure) Error() string { return fmt.Sprintf("%s failed on the box (exit %d)", f.Op, f.Code) }

// Check is the result of a command as an error when it did not end with 0.
func Check(op string, r Result, err error) (Result, error) {
	if err != nil {
		return r, fmt.Errorf("%s: %w", op, err)
	}
	if r.Code != 0 {
		return r, &Failure{Op: op, Code: r.Code}
	}
	return r, nil
}

// Get is the content of a file on the box, through ssh's output.
func Get(ctx context.Context, r Runner, ip, path string) ([]byte, error) {
	res, err := r.Run(ctx, ip, "cat "+Quote(path), nil, time.Minute)
	res, err = Check("read "+path, res, err)
	return []byte(res.Output), err
}

// Put writes content at path on the box, whole and atomically: staged beside it (a name of its own for each run) with
// its final owner and mode, checked against its sha-256 (an ssh that dropped mid-write leaves a short stage, which fails
// the check) and only then renamed over the old file. When since is not nil, the old file (none counts as empty) must
// still hold what since says just before the rename, else nothing is written and the error is ErrChanged. Any failure
// removes the stage and leaves the old file as it was. The content travels as ssh's input, never in a command.
func Put(ctx context.Context, r Runner, ip, path string, content []byte, owner, group string, mode os.FileMode, since *privatefile.Snapshot) error {
	res, err := r.Run(ctx, ip, AtomicWrite(path, content, owner, group, mode, since), content, 5*time.Minute)
	if err == nil && res.Code == ChangedExit && since != nil {
		return ErrChanged
	}
	_, err = Check("write "+path, res, err)
	return err
}

// AtomicWrite is the command that stores the bytes on its input at path (see Put).
func AtomicWrite(path string, content []byte, owner, group string, mode os.FileMode, since *privatefile.Snapshot) string {
	sum := sha256.Sum256(content)
	target := Quote(path)
	stage := Quote(path+".new") + ".$$"
	same := ""
	if since != nil {
		want := *since
		if want == privatefile.Absent { // on the box a file that is not there counts as an empty one
			want = sha256.Sum256(nil)
		}
		same = fmt.Sprintf(`{ [ "$(if [ -e %s ]; then cat %s; fi | sha256sum | cut -d' ' -f1)" = %s ] || { rm -f %s; exit %d; }; } && `,
			target, target, hex.EncodeToString(want[:]), stage, ChangedExit)
	}
	return fmt.Sprintf("umask 077; { rm -f %[1]s && cat > %[1]s && printf '%%s  %%s\\n' %[2]s %[1]s | sha256sum -c --status && chown %[3]s:%[4]s %[1]s && chmod %[5]o %[1]s && %[6]smv -f %[1]s %[7]s; } || { rm -f %[1]s; exit 1; }",
		stage, hex.EncodeToString(sum[:]), Quote(owner), Quote(group), mode.Perm(), same, target)
}

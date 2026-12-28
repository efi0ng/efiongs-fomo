package scan

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/efi0ng/efiongs-fomo/command"
)

// environ is the hook's environment, with replace refs off: a push sends the objects themselves, not their replacements.
func environ() []string { return append(os.Environ(), "GIT_NO_REPLACE_OBJECTS=1") }

// git runs git in the worktree and hands read its whole output, however long.
func (s Scanner) git(stdin string, read func(*bufio.Reader) error, args ...string) error {
	cmd := command.New("git", args...)
	cmd.Dir, cmd.Env = s.Dir, environ()
	cmd.Stdin = strings.NewReader(stdin)
	var errs bytes.Buffer
	cmd.Stderr = &errs
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("cannot run git: %w", err)
	}
	in := bufio.NewReader(out)
	readErr := read(in)
	// What read left is drained, so git can end.
	_, drainErr := io.Copy(io.Discard, in)
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("git %s: %w %s", args[0], err, strings.TrimSpace(errs.String()))
	}
	return errors.Join(readErr, drainErr)
}

func (s Scanner) output(args ...string) (string, error) {
	var data []byte
	err := s.git("", func(r *bufio.Reader) (err error) {
		data, err = io.ReadAll(r)
		return err
	}, args...)
	return string(data), err
}

// objects reads each object in turn and hands it to each, with its place in ids.
func (s Scanner) objects(ids []string, each func(i int, data []byte)) error {
	if len(ids) == 0 {
		return nil
	}
	return s.git(strings.Join(ids, "\n")+"\n", func(r *bufio.Reader) error {
		for i, id := range ids {
			header, err := r.ReadString('\n')
			if err != nil {
				return fmt.Errorf("cannot read object %s: %w", id, err)
			}
			fields := strings.Fields(header) // <id> <type> <size>, or <id> missing
			if len(fields) != 3 {
				return fmt.Errorf("cannot read object %s", id)
			}
			size, err := strconv.Atoi(fields[2])
			if err != nil {
				return fmt.Errorf("cannot read object %s: %w", id, err)
			}
			data := make([]byte, size+1) // the content and a newline
			if _, err := io.ReadFull(r, data); err != nil {
				return fmt.Errorf("cannot read object %s: %w", id, err)
			}
			each(i, data[:size])
		}
		return nil
	}, "cat-file", "--batch")
}

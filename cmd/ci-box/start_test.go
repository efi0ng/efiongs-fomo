package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
)

// The live box never takes a program file: a program without a trial name is a bad command line, refused before any key is read or any call made.
func TestAProgramFileWithoutATrialNameIsABadCommandLine(t *testing.T) {
	box := boxFile(t)
	var out, errs bytes.Buffer
	code := run([]string{"start", "--program", "ci-box-linux", "--box", box}, &out, &errs)
	if code != exitUsage || !strings.Contains(errs.String(), "--program is only for a trial box") || out.Len() != 0 {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out.String(), errs.String())
	}
}

// boxFile is a central Droplet's box file written for the test.
func boxFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "central.toml")
	if err := os.WriteFile(path, []byte(boxtest.CentralText), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

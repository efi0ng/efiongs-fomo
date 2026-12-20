package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
)

// The live box never takes a program file: a program without a trial name is a bad command line, refused before any key is read or any call made.
func TestAProgramFileWithoutATrialNameIsABadCommandLine(t *testing.T) {
	config := filepath.Join(boxtest.Project(t), "factory.toml")
	var out, errs bytes.Buffer
	code := run([]string{"start", "--program", "ci-box-linux", "--config", config}, &out, &errs)
	if code != exitUsage || !strings.Contains(errs.String(), "--program is only for a trial box") || out.Len() != 0 {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out.String(), errs.String())
	}
}

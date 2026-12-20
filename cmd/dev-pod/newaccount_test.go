package main

import (
	"bytes"
	"runtime"
	"strings"
	"testing"
)

// `target new-account` needs --user and --folder and refuses a name or path the machine file would refuse, all exit 2 before anything runs;
// on another system a good line says where the steps are and changes nothing (exit 0).
func TestNewAccountFlagsAndTheOtherSystem(t *testing.T) {
	for _, args := range [][]string{
		{"target", "new-account"},
		{"target", "new-account", "--user", "worker"},
		{"target", "new-account", "--user", "bad name", "--folder", `C:\fomo`},
		{"target", "new-account", "--user", "worker", "--folder", `fomo`},
	} {
		var out, errs bytes.Buffer
		if code := runMain(args, &out, &errs); code != exitUsage {
			t.Errorf("%v: exit %d, want %d (%s)", args, code, exitUsage, errs.String())
		}
	}
	if runtime.GOOS == "windows" {
		return
	}
	var out, errs bytes.Buffer
	if code := runMain([]string{"target", "new-account", "--user", "worker", "--folder", `C:\fomo`, "--dry-run"}, &out, &errs); code != exitDone || !strings.Contains(out.String(), "A Linux account") {
		t.Errorf("another system: exit %d, %q %q", code, out.String(), errs.String())
	}
}

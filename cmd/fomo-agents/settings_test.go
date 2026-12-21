package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingsCommandWritesThenSaysNothingChanged(t *testing.T) {
	root := t.TempDir()
	home, temp, clone := filepath.Join(root, "home"), filepath.Join(root, "tmp"), filepath.Join(root, "work", "a")
	for _, d := range []string{home, clone} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(clone, "factory.toml"), []byte("[agents.opencode]\nmodel = \"p/m:high\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	args := []string{"settings", "--home", home, "--temp", temp, "--clone", clone}
	var out, errs bytes.Buffer
	if code := run(args, &out, &errs, env{}); code != exitDone || !strings.Contains(out.String(), "settings: 3 of 3 files changed") {
		t.Fatalf("first run = %d %q %q", code, out.String(), errs.String())
	}
	out.Reset()
	if code := run(args, &out, &errs, env{}); code != exitDone || !strings.Contains(out.String(), "nothing changed") {
		t.Fatalf("second run = %d %q %q", code, out.String(), errs.String())
	}
	if code := run([]string{"settings", "--home", home}, &out, &errs, env{}); code != exitUsage {
		t.Fatalf("no clone = %d, want %d", code, exitUsage)
	}
	if code := run([]string{"settings", "--home", clone, "--temp", temp, "--clone", clone}, &out, &errs, env{}); code != exitFailed {
		t.Fatalf("a clone in the home folder = %d, want %d", code, exitFailed)
	}
}

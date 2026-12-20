package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// `memory` prints one JSON line with the clock's time (or the one it is given) and nothing else; a stray word is a bad command line.
func TestTheMemoryCommandPrintsOneLine(t *testing.T) {
	proc := filepath.Join(t.TempDir(), "proc")
	if err := os.MkdirAll(proc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proc, "loadavg"), []byte("1.50 1 1 1/2 3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	clock := func() time.Time { return time.Unix(1796000123, 0) }
	var out bytes.Buffer
	if err := memoryCommand([]string{"--proc", proc, "--passwd", filepath.Join(proc, "none")}, &out, clock); err != nil {
		t.Fatal(err)
	}
	var line map[string]any
	if err := json.Unmarshal(out.Bytes(), &line); err != nil || strings.Count(out.String(), "\n") != 1 || line["t"] != float64(1796000123) || line["load1"] != 1.5 {
		t.Errorf("the output is %q (%v)", out.String(), err)
	}
	if err := memoryCommand([]string{"stray"}, &out, clock); err == nil {
		t.Error("a stray word was accepted")
	}
}

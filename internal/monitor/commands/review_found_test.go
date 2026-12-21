package commands_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/commands"
)

// The review of the branch found these (VRL-1285); each held a bug this branch fixed.


func TestCommandLogsDoNotOverwriteAtTheSameMillisecond(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	first, err := commands.NewLog(dir, "start:droplet", "Start", now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := commands.NewLog(dir, "stop_start:droplet", "Stop", now)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(first)
	if err != nil || first == second || !strings.Contains(string(data), "start:droplet") {
		t.Errorf("first log overwritten: same path=%t, contents=%q, error=%v", first == second, data, err)
	}
}

package commands

import (
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/sources"
)

// A lost log would offer a second command on a box one is still working on.
func TestACommandThatStillRunsIsNeverHiddenByNewerLogs(t *testing.T) {
	for id, limit := range limits {
		if limit >= sources.MayRunFor {
			t.Errorf("%s may run %v, longer than a log is kept for", id, limit)
		}
	}
	dir := t.TempDir()
	now := time.Now()
	old, err := NewLog(dir, "start:droplet", "Start", now.Add(-2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("# {\"action\": \"start:droplet\", \"title\": \"Start\"}\n# pid 4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(old, now.Add(-2*time.Hour), now.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	for i := range keepLogs + 1 {
		if _, err := NewLog(dir, fmt.Sprintf("stop:box:other-%d", i), "Stop", now.Add(time.Duration(i)*time.Millisecond)); err != nil {
			t.Fatal(err)
		}
	}
	alive := func(pid int) bool { return pid == 4 }
	a, err := sources.ReadActivity([]sources.LogDir{{FS: os.DirFS(dir)}}, alive, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if pids, _ := runningStarts(dir, alive); !slices.Contains(a.RunningActions, "start:droplet") || !slices.Equal(pids, []int{4}) {
		t.Errorf("after %d newer logs: running %q, Start wrappers %v", keepLogs+1, a.RunningActions, pids)
	}
}

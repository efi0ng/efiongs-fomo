package memory_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/memory"
)

// put writes the fake /proc and passwd files of a test.
func put(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		file := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// The line names the three processes with the most resident memory by their name and user and never holds a command line, whatever a process was
// started with; a figure the box does not have is null, and a name cannot break out of its string.
func TestTheMemoryLineNamesProcessesAndNeverHoldsACommandLine(t *testing.T) {
	root := t.TempDir()
	put(t, root, map[string]string{
		"proc/meminfo":         "MemTotal:        1985000 kB\nMemAvailable:     640000 kB\nSwapTotal:       2097152 kB\nSwapFree:        1978000 kB\n",
		"proc/loadavg":         "0.52 0.40 0.30 1/200 999\n",
		"proc/cpuinfo":         "processor\t: 0\nmodel name\t: x\n\nprocessor\t: 1\n",
		"proc/pressure/memory": "some avg10=1.25 avg60=0.50 avg300=0.10 total=1234\nfull avg10=9.00 avg60=9.00 avg300=0.00 total=0\n",
		"proc/10/status":       "Name:\ttest-runner\nUid:\t1001\t1001\t1001\t1001\nVmRSS:\t   943104 kB\n",
		"proc/10/cmdline":      "runner\x00--token=ghp_SECRETTOKEN\x00",
		"proc/20/status":       "Name:\tbroker\nUid:\t990\t990\t990\t990\nVmRSS:\t    51200 kB\n",
		"proc/30/status":       "Name:\ta\"b\\c\nUid:\t77\t77\nVmRSS:\t    10240 kB\n",
		"proc/40/status":       "Name:\tsmall\nUid:\t0\t0\nVmRSS:\t     1024 kB\n",
		"proc/50/status":       "Name:\tkernel-thread\nUid:\t0\t0\n",
		"passwd":               "agent:x:1001:1001::/h:/s\nci:x:990:990::/h:/s\nroot:x:0:0::/r:/s\n",
	})
	got := memory.Line(memory.Where{Proc: filepath.Join(root, "proc"), Passwd: filepath.Join(root, "passwd"), Now: 1796000000})
	want := `{"t": 1796000000, "mem_total_mb": 1938, "mem_available_mb": 625, "swap_total_mb": 2048, "swap_free_mb": 1931, "load1": 0.52, "cpus": 2, "psi_some_avg10": 1.25, "psi_some_avg60": 0.50, ` +
		`"top": [{"name": "test-runner", "user": "agent", "mb": 921}, {"name": "broker", "user": "ci", "mb": 50}, {"name": "a\"b\\c", "user": "77", "mb": 10}]}`
	if got != want {
		t.Errorf("the line is\n%s\nwant\n%s", got, want)
	}
	if strings.Contains(got, "SECRET") || strings.Contains(got, "token") || strings.Contains(got, "\n") {
		t.Errorf("the line holds a command line or breaks: %s", got)
	}
	if empty := memory.Line(memory.Where{Proc: filepath.Join(root, "none"), Passwd: filepath.Join(root, "none"), Now: 5}); !strings.Contains(empty, `"load1": null`) ||
		!strings.Contains(empty, `"psi_some_avg10": null`) || !strings.HasSuffix(empty, `"top": []}`) {
		t.Errorf("with no files the line is %s", empty)
	}
}

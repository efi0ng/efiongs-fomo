package sources

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/formats"
)

func memoryLine(t int64, mem int) string {
	return fmt.Sprintf(`{"t": %d, "mem_total_mb": 1938, "mem_available_mb": %d, "swap_total_mb": 2048, "swap_free_mb": 1931, "load1": 0.5, "cpus": 2, "psi_some_avg10": null, "psi_some_avg60": null, "top": []}`, t, mem)
}

func TestTheHistoryFileFillsTheLastHourAtStartAndItsTrimKeepsEveryNewerLineAsItWas(t *testing.T) {
	at := time.Unix(1796000000+30, 0).UTC()
	day := int64(86400)
	lines := []string{memoryLine(at.Unix()-15*day, 1), "not a reading", memoryLine(at.Unix()-13*day, 2), memoryLine(at.Unix()-7200, 3), memoryLine(at.Unix()-1800, 4), memoryLine(at.Unix()-60, 5)}
	state := t.TempDir()
	file := filepath.Join(state, "box-memory.jsonl")
	if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := NewBoxStore(nil, state, func() time.Time { return at })
	got := store.take([]byte(`{"listening_s": 200}`)).Central
	if len(got) != 2 || got[0].MemAvailableMB != 4 || got[1].MemAvailableMB != 5 {
		t.Errorf("the last hour from the file: %+v", got)
	}
	data, _ := os.ReadFile(file)
	if want := strings.Join([]string{lines[2], lines[3], lines[4], lines[5]}, "\n") + "\n"; string(data) != want {
		t.Errorf("the trim kept\n%s\nwant\n%s", data, want)
	}
	sample := strings.TrimSpace(formats.Sample(t, "box-memory.json")) // the line the box's memory timer writes
	got = store.take([]byte(`{"listening_s": 200, "central": [` + sample + `]}`)).Central
	if len(got) != 3 || got[2].MemAvailableMB != 625 || got[2].PSIAvg60 == nil || *got[2].PSIAvg60 != 0.5 || got[2].Top[0].Name != "pytest" {
		t.Errorf("the sample line, its pressure and top process: %+v", got)
	}
}

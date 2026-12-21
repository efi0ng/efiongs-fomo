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

var ok = "0" // the exit code of a journalctl that worked

func memoryLine(t int64, mem int) string {
	return fmt.Sprintf(`{"t": %d, "mem_total_mb": 1938, "mem_available_mb": %d, "swap_total_mb": 2048, "swap_free_mb": 1931, "load1": 0.5, "cpus": 2, "psi_some_avg10": null, "psi_some_avg60": null, "top": []}`, t, mem)
}

func memoryBox(journal, code *string) (*fakeBox, Box) {
	f := &fakeBox{answers: map[string][2]string{"status --json": {"0", tailnetAnswer}}}
	f.before = func(f *fakeBox) { f.answers["-o cat"] = [2]string{*code, *journal} }
	return f, f.box()
}

func TestTheBoxMemoryReadSkipsWhatItDoesNotUnderstandKeepsNewLinesOnceAndNeverAsksFurtherBackThanAnHour(t *testing.T) {
	sample := strings.TrimSpace(formats.Sample(t, "box-memory.json")) // the line Step 2's script writes
	at := time.Unix(1796000000+30, 0).UTC()
	journal := strings.Join([]string{memoryLine(1796000000-3700, 100), "-- No entries --", sample, `{"t": 5}`, sample, memoryLine(1796000060, 600)}, "\n")
	f, box := memoryBox(&journal, &ok)
	state := t.TempDir()
	source := BoxMemorySource(box, func() time.Time { return at }, state)
	value, err := source.Read()
	got := value.(BoxMemory).Readings
	if err != nil || len(got) != 2 || got[0].T != 1796000000 || got[1].T != 1796000060 || got[0].MemAvailableMB != 625 || got[0].PSIAvg60 == nil || *got[0].PSIAvg60 != 0.5 || got[0].Top[0].Name != "pytest" {
		t.Fatalf("readings %+v %v", got, err)
	}
	if last := f.calls[len(f.calls)-1]; !strings.HasSuffix(last, fmt.Sprintf("journalctl -u acme-box-memory --since @%d -o cat", 1796000030-3600)) {
		t.Errorf("first ask %q", last)
	}
	at = at.Add(time.Minute)
	if value, _ = source.Read(); len(value.(BoxMemory).Readings) != 2 {
		t.Errorf("a line seen before was counted again: %+v", value)
	}
	if last := f.calls[len(f.calls)-1]; !strings.HasSuffix(last, "--since @1796000061 -o cat") {
		t.Errorf("second ask %q", last)
	}
	kept, _ := os.ReadFile(filepath.Join(state, "box-memory.jsonl"))
	if strings.Count(string(kept), "\n") != 2 {
		t.Errorf("the history file holds each new reading once: %q", kept)
	}
}

func TestAFailedMemoryReadAddsNothingAndKeepsWhatItHad(t *testing.T) {
	at := time.Unix(1796000030, 0).UTC()
	journal, code := memoryLine(1796000000, 600), "0"
	f, box := memoryBox(&journal, &code)
	source := BoxMemorySource(box, func() time.Time { return at }, "")
	source.Read()
	code, journal = "2", memoryLine(1796000020, 700)
	if value, err := source.Read(); err != nil || len(value.(BoxMemory).Readings) != 1 {
		t.Errorf("a failed ask: %+v %v", value, err)
	}
	f.answers["status --json"] = [2]string{"0", `{"Peer": {}}`} // off the tailnet: nothing asked
	before := len(f.calls)
	if value, err := source.Read(); err != nil || len(value.(BoxMemory).Readings) != 1 || strings.Contains(strings.Join(f.calls[before:], "|"), "journalctl") {
		t.Errorf("a box not on the tailnet: %+v %v %v", value, err, f.calls[before:])
	}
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
	journal := ""
	_, box := memoryBox(&journal, &ok)
	value, _ := BoxMemorySource(box, func() time.Time { return at }, state).Read()
	if got := value.(BoxMemory).Readings; len(got) != 2 || got[0].MemAvailableMB != 4 || got[1].MemAvailableMB != 5 {
		t.Errorf("the last hour from the file: %+v", got)
	}
	data, _ := os.ReadFile(file)
	if want := strings.Join([]string{lines[2], lines[3], lines[4], lines[5]}, "\n") + "\n"; string(data) != want {
		t.Errorf("the trim kept\n%s\nwant\n%s", data, want)
	}
}

func TestAfterAGapTheJournalReadReachesBackToTheLastKeptReadingButNeverFurtherThanFourteenDays(t *testing.T) {
	for _, tc := range []struct {
		gap  time.Duration
		back time.Duration
	}{{3 * time.Hour, 3 * time.Hour}, {20 * 24 * time.Hour, 14 * 24 * time.Hour}} {
		last := time.Unix(1796000000, 0).UTC()
		state := t.TempDir()
		if err := os.WriteFile(filepath.Join(state, "box-memory.jsonl"), []byte(memoryLine(last.Unix(), 600)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		journal, code, at := "", "0", last.Add(tc.gap)
		f, box := memoryBox(&journal, &code)
		value, err := BoxMemorySource(box, func() time.Time { return at }, state).Read()
		if err != nil || len(value.(BoxMemory).Readings) != 0 {
			t.Fatalf("the graph shows only the last hour: %+v %v", value, err)
		}
		want := fmt.Sprintf("--since @%d -o cat", max(last.Unix()+1, at.Add(-tc.back).Unix()))
		if got := f.calls[len(f.calls)-1]; !strings.HasSuffix(got, want) {
			t.Errorf("gap %v: asked %q, want ...%s", tc.gap, got, want)
		}
	}
}

package sources

import (
	"encoding/json"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/landingstage"
)

// ObservedMerge is a run seen to end: when it began, when the runner was seen idle, and its pull request (0 when not known).
type ObservedMerge struct {
	StartedAt, IdleAt time.Time
	Number            int
}

// MergeWatch keeps the runner's last busy-to-idle observation with its reading, even if the window misses that transition.
type MergeWatch struct {
	busy    bool
	started time.Time
	number  int
	last    *ObservedMerge
}

// Observe notes one reading of the runner (merging, with the run's record) and returns the last run seen to end.
func (w *MergeWatch) Observe(merging bool, record landingstage.Record, now time.Time) *ObservedMerge {
	if merging {
		started, ok := landingstage.ParseTime(stringOf(record["started"]))
		if !ok || started.After(now) {
			started = now
		}
		w.busy, w.started, w.number = true, started, 0
		if n, ok := record["pr"].(json.Number); ok {
			if v, err := n.Int64(); err == nil {
				w.number = int(v)
			}
		}
	} else if w.busy {
		w.last = &ObservedMerge{w.started, now, w.number}
		w.busy = false
	}
	return w.last
}

func stringOf(v any) string { s, _ := v.(string); return s }

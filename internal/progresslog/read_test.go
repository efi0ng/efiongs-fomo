package progresslog

import (
	"context"
	"github.com/efi0ng/efiongs-fomo/internal/progresslog/logtest"
	"strings"
	"testing"
)

// A log in today's shape (two-line headers, keys as the writers make them) reads back byte for byte: the entries in key
// order, one newline between them, and only one session's with a session id. The fixture's names are neutral.
func TestALogInTodaysShapeReadsBackByteForByte(t *testing.T) {
	first := "## 2026-12-13T16:16:39.972Z | step STEP-1 | orchestrator\nsession sess-a | harness claude-code | model unknown | head 83bb9ad791b8\n\nfirst note\n"
	second := "## 2026-12-13T16:20:01.005Z | step STEP-1 | executor\nsession proc-0123456789ab | harness unknown | model prov/m1 | head 83bb9ad791b8\n\nsecond, with café\n\n- a list\n"
	third := "## 2026-12-13T17:00:00.000Z | step STEP-2 | executor\nsession sess-a | harness claude-code | model unknown | head aaaaaaaaaaaa\n\nthird\n"
	const base = "records/progress/demo-1-sample/"
	b := logtest.New(
		base+"entries/1797178599972-STEP-1-orchestrator-111111.md", first,
		base+"entries/1797178801005-STEP-1-executor-222222.md", second,
		base+"entries/1797181200000-STEP-2-executor-333333.md", third,
		base+"entries/9999999999999-STEP-9-executor-444444.txt", "not a note",
		base+"snapshots/1797181300000.md", "an old snapshot",
		"records/progress/demo-1-sample-two/entries/1-S-r-aaaaaa.md", "another plan's note\n")
	store := Store{Bucket: b, Folder: "records"}
	for session, want := range map[string]string{"": first + "\n" + second + "\n" + third, "sess-a": first + "\n" + third, "proc-0123456789ab": second, "nobody": ""} {
		got, err := store.Compose(context.Background(), "demo-1-sample", session)
		if err != nil || string(got) != want {
			t.Errorf("session %q: %q, %v", session, got, err)
		}
	}
	if got, _ := store.Compose(context.Background(), "no-such-plan", ""); len(got) != 0 {
		t.Errorf("a plan with no notes: %q", got)
	}
}

// The link: the composed log stored once under snapshots/<ms>.md, a 24-hour signed link returned, nothing stored and no
// link when there are no entries.
func TestTheLinkStoresOneSnapshotAndSignsIt(t *testing.T) {
	b := logtest.New("progress/demo-1-sample/entries/1-S-r-aaaaaa.md", "note\n")
	store := Store{Bucket: b}
	link, err := store.Snapshot(context.Background(), "demo-1-sample", func() int64 { return 1797181300000 })
	if err != nil || !strings.Contains(link, "/progress/demo-1-sample/snapshots/1797181300000.md?") || !strings.Contains(link, "method=GET&ttl=24h0m0s") {
		t.Fatalf("link %q, %v", link, err)
	}
	if b.Objects["progress/demo-1-sample/snapshots/1797181300000.md"] != "note\n" || len(b.Objects) != 2 {
		t.Errorf("stored %v", b.Objects)
	}
	empty := logtest.New()
	if link, err := (Store{Bucket: empty}).Snapshot(context.Background(), "demo-1-sample", func() int64 { return 1 }); link != "" || err != nil || len(empty.Objects) != 0 {
		t.Errorf("a plan with no notes: %q, %v, %v", link, err, empty.Objects)
	}
}

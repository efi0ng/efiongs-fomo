package files_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/boxtest"
	"github.com/efi0ng/efiongs-fomo/internal/cibox/files"
)

// A changed box file goes to the box root's and mode 600; a copy that changed since it was read is left alone, and a box with no copy is given none.
func TestABoxPushWritesOnlyOverTheCopyItRead(t *testing.T) {
	for name, c := range map[string]struct {
		onBox, meanwhile string
		refused          bool
		want             string
		writes           int
	}{
		"changed":            {onBox: "old\n", want: "rewritten; its next set-up reads it", writes: 1},
		"the same":           {onBox: boxtest.CentralText, want: "unchanged"},
		"changed since read": {onBox: "old\n", meanwhile: "another push\n", refused: true, want: "changed meanwhile; nothing was written"},
		"not a central box":  {refused: true, want: "has no box file, so it is not a central Droplet"},
	} {
		r := newRig(t)
		r.cibox = boxtest.Central(t)
		r.box.files = map[string]string{}
		if c.onBox != "" {
			r.box.files[cibox.BoxCopy] = c.onBox
		}
		if c.meanwhile != "" {
			r.box.beforeWrite = func() { r.box.files[cibox.BoxCopy] = c.meanwhile }
		}
		d := r.deps()
		d.Tailnet = onlineBox{[]string{"example-factory"}}
		err := files.PushBox(context.Background(), d, "example-factory")
		if errors.Is(err, files.ErrRefused) != c.refused || !strings.Contains(r.said(), c.want) || len(r.box.writes) != c.writes {
			t.Errorf("%s: %v, said %q, writes %v", name, err, r.said(), r.box.writes)
		}
		if c.writes == 1 {
			if w := r.box.writes[0]; w.path != cibox.BoxCopy || w.owner != "root" || w.mode != "600" || w.content != boxtest.CentralText {
				t.Errorf("wrote %+v", w)
			}
		}
		if c.meanwhile != "" && r.box.files[cibox.BoxCopy] != c.meanwhile {
			t.Errorf("%s: the other push's file was written over", name)
		}
	}
}

package cardtext

import (
	"reflect"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/gitfixture"
)

const card = `---
paths:
  - src
---
# Thing

## Gotchas
* **Invariants:** not a card section here.
  * Nor this.

## Quality
* **What matters most:** x.
* **Invariants:**
  * One line.
  * A wrapped one that goes
    on to a second line
    and a third.

  - A dashed bullet after a blank line.
* **Evidence a change needs:** a test.
  * Not an invariant.

## Removed
None.
`

func TestInvariantsAreTheSubBulletsUnderInvariantsInQualityWrappedLinesJoined(t *testing.T) {
	want := []string{"One line.", "A wrapped one that goes on to a second line and a third.", "A dashed bullet after a blank line."}
	if got := Invariants(card); !reflect.DeepEqual(got, want) {
		t.Errorf("%q", got)
	}
	if got := Invariants("## Quality\n* **Invariants:** None.\n* **Evidence:** x\n"); len(got) != 0 {
		t.Errorf("an inline value is no list: %q", got)
	}
}

func TestReadsCardsFromDiskAndFromARefLeavingOutTheIndex(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"docs/map/a.md": "one\r\n", "docs/map/README.md": "index", "docs/map/removed.md": "r", "docs/map/b.md": "b"}, nil)
	gitfixture.Write(t, p.Main, "docs/map/a.md", "two\n")
	disk, err := Read(p.Main, "")
	if err != nil || !reflect.DeepEqual(disk, []File{{"a.md", "two\n"}, {"b.md", "b"}}) {
		t.Fatalf("disk %v %v", disk, err)
	}
	at, err := Read(p.Main, "main")
	if err != nil || !reflect.DeepEqual(at, []File{{"a.md", "one\n"}, {"b.md", "b"}}) {
		t.Fatalf("ref %v %v", at, err)
	}
	if _, err := Read(p.Main, "no-such-ref"); err == nil {
		t.Error("an unknown ref was read")
	}
}

func TestAMissingMapFolderIsNoCardsOnDiskAsAtARef(t *testing.T) {
	p := gitfixture.New(t, map[string]string{"README": "no map here"}, nil)
	for _, ref := range []string{"", "main"} {
		if got, err := Read(p.Main, ref); err != nil || len(got) != 0 {
			t.Errorf("ref %q: %v %v", ref, got, err)
		}
	}
}

func TestInvariantListGivesTheLinesEachItemSitsOn(t *testing.T) {
	header, items := InvariantList(card)
	if header != 12 {
		t.Errorf("header line %d", header)
	}
	want := []Item{{"One line.", 13, 13}, {"A wrapped one that goes on to a second line and a third.", 14, 16}, {"A dashed bullet after a blank line.", 18, 18}}
	if !reflect.DeepEqual(items, want) {
		t.Errorf("got %+v", items)
	}
	if header, items := InvariantList("# x\n\n## Quality\nNone known\n"); header != -1 || len(items) != 0 {
		t.Errorf("no list: %d %v", header, items)
	}
}

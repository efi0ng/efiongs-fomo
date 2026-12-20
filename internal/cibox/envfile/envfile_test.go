package envfile

import (
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// A file dump writes is read back by the computer's reader as the same pairs, and a value it cannot write is refused by the key's name.
func TestDumpWritesWhatTheReaderReadsBackAndRefusesWhatItCannotWrite(t *testing.T) {
	pairs := []Pair{{"A", "plain"}, {"B", " padded "}, {"C", "has # hash"}, {"D", `"quoted"`}}
	text, err := Dump(pairs)
	if err != nil {
		t.Fatal(err)
	}
	got, err := secretfile.Parse(text, "x")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pairs {
		if got[p.Key] != p.Value {
			t.Errorf("%s: %q read back as %q (text %q)", p.Key, p.Value, got[p.Key], text)
		}
	}
	for _, bad := range []Pair{{"E", "\"it's\""}, {"F", "a\nb"}} {
		_, err := Dump([]Pair{bad})
		if err == nil || !strings.Contains(err.Error(), bad.Key+":") || strings.Contains(err.Error(), "it's") || strings.Contains(err.Error(), "a\nb") {
			t.Errorf("%s: %v", bad.Key, err)
		}
	}
}

// A file read keeps the box's lines in their order (comments and repeats aside), a change replaces a value in its place or adds it last, and a line outside the
// format is refused by its number, never its text.
func TestAFileIsReadInOrderAndAChangeKeepsTheOtherLines(t *testing.T) {
	pairs, err := Parse("# c\nB=2\nA=\"x y\"\nB=3\n", "settings.env")
	if err != nil || len(pairs) != 2 || pairs[0] != (Pair{"B", "3"}) || pairs[1] != (Pair{"A", "x y"}) {
		t.Fatalf("%v %v", pairs, err)
	}
	text, err := Dump(With(With(pairs, "A", "1"), "C", "9"))
	if err != nil || text != "B=3\nA=1\nC=9\n" {
		t.Errorf("%q %v", text, err)
	}
	bom, err := Parse("\ufeffFIRST=kept\nSECOND=old\n", "settings.env")
	if text, _ := Dump(With(bom, "SECOND", "new")); err != nil || text != "FIRST=kept\nSECOND=new\n" {
		t.Errorf("a file that starts with a byte order mark keeps its first setting: %q %v", text, err)
	}
	if _, err := Parse("A=1\nsentinel line\n", "settings.env"); err == nil || !strings.Contains(err.Error(), "line 2") || strings.Contains(err.Error(), "sentinel") {
		t.Errorf("%v", err)
	}
}

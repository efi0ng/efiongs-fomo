package start

import (
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/secretfile"
)

// A file dump writes is read back by the computer's reader as the same pairs, and a value it cannot write is refused by the key's name.
func TestDumpWritesWhatTheReaderReadsBackAndRefusesWhatItCannotWrite(t *testing.T) {
	pairs := []pair{{"A", "plain"}, {"B", " padded "}, {"C", "has # hash"}, {"D", `"quoted"`}}
	text, err := dump(pairs)
	if err != nil {
		t.Fatal(err)
	}
	got, err := secretfile.Parse(text, "x")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pairs {
		if got[p.key] != p.value {
			t.Errorf("%s: %q read back as %q (text %q)", p.key, p.value, got[p.key], text)
		}
	}
	for _, bad := range []pair{{"E", "\"it's\""}, {"F", "a\nb"}} {
		_, err := dump([]pair{bad})
		if err == nil || !strings.Contains(err.Error(), bad.key+":") || strings.Contains(err.Error(), "it's") || strings.Contains(err.Error(), "a\nb") {
			t.Errorf("%s: %v", bad.key, err)
		}
	}
}

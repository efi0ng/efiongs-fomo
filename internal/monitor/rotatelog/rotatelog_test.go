package rotatelog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheLogRotatesAtItsSizeAndKeepsOnlyTheNewestBackups(t *testing.T) {
	path := filepath.Join(t.TempDir(), "logs", "monitor.log")
	log := Open(path, 100, 2)
	for _, word := range []string{"one", "two", "three", "four"} {
		log.Line(word + strings.Repeat("-", 60))
	}
	read := func(p string) string {
		data, err := os.ReadFile(p)
		if err != nil {
			return ""
		}
		return string(data)
	}
	for i, file := range []struct{ path, word string }{{path, "four"}, {path + ".1", "three"}, {path + ".2", "two"}} {
		if !strings.Contains(read(file.path), file.word) {
			t.Errorf("file %d (%s) does not hold %q: %q", i, file.path, file.word, read(file.path))
		}
	}
	if _, err := os.Stat(path + ".3"); err == nil {
		t.Error("a third backup was kept")
	}
	if strings.Contains(read(path)+read(path+".1")+read(path+".2"), "one---") {
		t.Error("the oldest line was not dropped")
	}
}

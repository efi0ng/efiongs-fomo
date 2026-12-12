package agentsettings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMergeKeepsEveryOtherKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	os.WriteFile(path, []byte(`{"theme":"dark","n":1.50,"extensions":["/mine.ts"],"permissions":{"allow":["a<b"]}}`), 0o600)
	change := Change{ModelKey: "defaultModel", Model: "p/m", Extension: "/e.ts"}
	for i := 0; i < 2; i++ { // twice: the extension is registered once
		if err := Merge(path, change); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(path)
	text := string(data)
	for _, want := range []string{`"theme": "dark"`, `"n": 1.50`, `"a<b"`, `"defaultModel": "p/m"`, `"/mine.ts"`} {
		if !strings.Contains(text, want) {
			t.Errorf("lost %s:\n%s", want, text)
		}
	}
	if strings.Count(text, `"/e.ts"`) != 1 {
		t.Errorf("extension not registered exactly once:\n%s", text)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("mode changed to %v", info.Mode().Perm())
	}
}

func TestMergeRefusesAFileThatDoesNotParse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	broken := "{\n // a comment\n \"theme\": \"dark\",\n}"
	os.WriteFile(path, []byte(broken), 0o644)
	if err := Merge(path, Change{ModelKey: "model", Model: "m"}); err == nil {
		t.Fatal("a broken file was accepted")
	}
	if data, _ := os.ReadFile(path); string(data) != broken {
		t.Errorf("a refused file was changed:\n%s", data)
	}
}

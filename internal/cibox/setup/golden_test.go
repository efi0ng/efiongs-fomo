package setup_test

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
)

// dump is everything a set-up did to the fake box, in order, then the files it leaves with their owner and mode: the box's texts and layout.
func (w *world) dump() string {
	var b strings.Builder
	for _, e := range w.host.Events {
		fmt.Fprintf(&b, "%s path=%s owner=%s group=%s mode=%o argv=%q\n%s\n--\n", e.Kind, e.Path, e.Owner, e.Group, e.Mode, e.Argv, e.Text)
	}
	names := make([]string, 0, len(w.host.Files))
	for name := range w.host.Files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		f := w.host.Files[name]
		fmt.Fprintf(&b, "file %s %s:%s %o\n%s\n==\n", name, f.Owner, f.Group, f.Mode, f.Data)
	}
	return b.String()
}

// A settings file that names the box's present folders, sudoers file and deploy-key proof gives the same texts and layout as the golden, which was captured from the
// code before those names became optional (and, with them, defaults): a live box's self-update after a release moves no folder, file or mode of it.
func TestASettingsFileNamingTodaysValuesGivesTheGoldenSetUp(t *testing.T) {
	golden := filepath.Join("testdata", "setup-golden.txt")
	live := newWorld(t)
	live.inUse()
	if err := live.run(master); err != nil {
		t.Fatal(err)
	}
	fresh := newWorld(t)
	if err := fresh.run(setup.Options{Target: "master", Trial: true}); err != nil {
		t.Fatal(err)
	}
	got := "### live box\n" + live.dump() + "### trial box\n" + fresh.dump()
	if out := os.Getenv("SETUP_GOLDEN_WRITE"); out != "" {
		if err := os.WriteFile(out, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("the set-up differs from the golden %s; first difference:\n%s", golden, firstDifference(string(want), got))
	}
}

func firstDifference(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := 0; i < len(w) && i < len(g); i++ {
		if w[i] != g[i] {
			return fmt.Sprintf("line %d\nwant: %s\n got: %s", i+1, w[i], g[i])
		}
	}
	return fmt.Sprintf("one is longer: %d lines against %d", len(w), len(g))
}

package setup_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/cibox/setup"
)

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

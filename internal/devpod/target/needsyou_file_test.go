package target_test

import (
	"testing"

	"github.com/BurntSushi/toml"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/devpod/target"
)

// An accepted Windows work folder may hold an apostrophe: the file must still be TOML, and a plain folder keeps its literal form.
func TestTheNeedsYouFileIsTOMLForAFolderWithAnApostrophe(t *testing.T) {
	for folder, wantText := range map[string]string{
		`C:\O'Brien\work`: "",
		`C:\work`:         "source = \"pc.worker\"\nstate_dir = 'C:\\work\\needs-you'\n",
	} {
		r := target.Remote{Target: config.Target{OS: config.Windows, Folder: folder}}
		text := target.NeedsYouFile(r, "pc.worker")
		var got struct {
			StateDir string `toml:"state_dir"`
		}
		if _, err := toml.Decode(text, &got); err != nil || got.StateDir != r.Join("needs-you") {
			t.Errorf("%s: state_dir %q, %v\n%s", folder, got.StateDir, err, text)
		}
		if wantText != "" && text != wantText {
			t.Errorf("a plain folder's file changed:\n%s", text)
		}
	}
}

package target_test

import (
	"context"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/config"
	"github.com/efi0ng/efiongs-fomo/internal/modellogin"
)

// A Windows script whose encoded command line would not fit in one cmd.exe command line (8,191 characters) goes to the target as a
// private file and is run from it; a short one goes on the command line as before. No command line is over the limit.
func TestAWindowsScriptTooLongForOneCommandLineGoesToTheTargetAsAFileFirst(t *testing.T) {
	w := newWorld(t, config.Windows, modellogin.Answer{V: 1, Token: chatgptCanary})
	r := w.remote()
	if _, err := r.Run(context.Background(), "'short'", nil); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("Write-Output 'a line of a long script'\n", 200)
	if _, err := r.Run(context.Background(), long, []byte("input")); err != nil {
		t.Fatal(err)
	}
	cmds := w.srv.Commands()
	if len(cmds) != 4 {
		t.Fatalf("%d commands: a short run, then the long one's upload, its run and its removal", len(cmds))
	}
	for _, c := range cmds {
		if len(c.Line) > 8191 {
			t.Errorf("a command line of %d characters", len(c.Line))
		}
	}
	if !strings.Contains(cmds[0].Line, "-EncodedCommand") || !strings.Contains(script(cmds[1].Line), `\tmp\script-`) || !strings.HasPrefix(cmds[2].Line, "pwsh -NoProfile -NonInteractive -File ") ||
		!strings.Contains(script(cmds[3].Line), "Remove-Item") || cmds[1].Stdin != "$ErrorActionPreference = 'Stop'\n"+long || cmds[2].Stdin != "input" {
		t.Errorf("the commands: %q", []string{cmds[0].Line, script(cmds[1].Line), cmds[2].Line, script(cmds[3].Line)})
	}
}

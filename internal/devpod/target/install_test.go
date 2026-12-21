package target_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/devpod/target"
)

// Claims 1 and 3, on each system: an empty account gets all seven pinned tools, the Factory's three programs and the needs-you file,
// one line each; its harnesses then run as the launcher finds them; a second run downloads and uploads nothing; and one raised pin
// installs that tool only.
func TestAnEmptyAccountGetsEveryToolAtItsPinAndASecondRunChangesNothing(t *testing.T) {
	forEachSystem(t, func(t *testing.T, a *account) {
		a.release("one")
		tools := a.toolSet(nil)
		due, said, err := a.install(tools)
		if err != nil {
			t.Fatal(err)
		}
		if len(due.Items) != 11 || len(said) != 11 {
			t.Fatalf("an empty account is due %d things and said %d lines: %q", len(due.Items), len(said), due.Lines())
		}
		for _, line := range due.Lines() {
			if !strings.HasPrefix(line, "due: ") || !strings.HasSuffix(line, "(not installed)") {
				t.Errorf("a line that says what is due: %q", line)
			}
		}
		if err := target.CheckHarnesses(context.Background(), a.request(tools)); err != nil {
			t.Fatalf("the harnesses as installed: %v", err)
		}

		fetched, uploads := a.fetched(), a.uploads()
		due, said, err = a.install(tools)
		if err != nil || !due.Empty() || len(said) != 0 || a.fetched() != fetched || a.uploads() != uploads {
			t.Errorf("a second run: due %q, said %q, err %v, fetched %d more, uploaded %d more", due.Lines(), said, err, a.fetched()-fetched, a.uploads()-uploads)
		}

		raised := a.toolSet(map[string]string{"rg": "1.0.1"})
		due, said, err = a.install(raised)
		if err != nil || len(due.Items) != 1 || due.Items[0].Name != "rg" || len(said) != 1 {
			t.Fatalf("one raised pin: due %q, said %q, err %v", due.Lines(), said, err)
		}
		if n := a.fetched() - fetched; n != 1 || a.uploads()-uploads != 1 {
			t.Errorf("one raised pin fetched %d files and uploaded %d", n, a.uploads()-uploads)
		}
		if due, _, err = a.install(raised); err != nil || !due.Empty() {
			t.Errorf("after the raise: due %q, err %v", due.Lines(), err)
		}
	})
}

// Claims 2 and 6: a download whose checksum is not the pin's is refused after every download is in and before the first upload, so
// the target is as it was and nothing unchecked runs; a Linux target that is not x86_64 is refused before any download.
func TestAnInstallIsRefusedBeforeAnyChangeForAWrongChecksumOrAMachineTypeWithNoBuild(t *testing.T) {
	t.Run("wrong checksum", func(t *testing.T) {
		forEachSystem(t, func(t *testing.T, a *account) {
			a.release("one")
			tools := a.toolSet(nil)
			last := len(tools) - 1 // the others are fetched and good first: nothing of them may be uploaded either
			tools[last].Linux.SHA256 = strings.Repeat("0", 64)
			tools[last].Windows.SHA256 = strings.Repeat("0", 64)
			_, _, err := a.install(tools)
			if err == nil || !strings.Contains(err.Error(), "refused") || !strings.Contains(err.Error(), strings.Repeat("0", 64)) {
				t.Fatalf("a wrong checksum: %v", err)
			}
			if n := a.uploads(); n != 0 {
				t.Errorf("%d files were uploaded", n)
			}
			if _, err := os.Stat(filepath.Join(a.remote.Target.Folder, "tools")); err == nil {
				t.Error("the target's tools folder was made")
			}
		})
	})
	t.Run("machine type", func(t *testing.T) {
		forEachSystem(t, func(t *testing.T, a *account) {
			if a.windows {
				t.Skip("a Windows target is amd64 by the release's own rule")
			}
			a.srv.Reply = func(line string) (string, uint32, bool) {
				if line == "uname -m" {
					return "aarch64\n", 0, true
				}
				return "", 0, false
			}
			a.release("one")
			_, _, err := a.install(a.toolSet(nil))
			if err == nil || !strings.Contains(err.Error(), "aarch64") {
				t.Fatalf("an aarch64 target: %v", err)
			}
			if cmds := a.srv.Commands(); len(cmds) != 1 || a.fetched() != 0 {
				t.Errorf("%d commands were run and %d files fetched before the refusal", len(cmds), a.fetched())
			}
		})
	})
}

// Claims 4 and 5: the harnesses are run the way the launcher finds them. The pinned copy wins over a copy in the account's own
// path_first folder and one on its path; a harness at another version than its pin, and one that is not from the target's tools
// folder, each stop the set-up.
func TestTheSetUpStopsOnAHarnessAtAnotherVersionOrFromAnotherFolderAndThePinnedOneWins(t *testing.T) {
	forEachSystem(t, func(t *testing.T, a *account) {
		a.release("one")
		tools := a.toolSet(nil)
		if _, _, err := a.install(tools); err != nil {
			t.Fatal(err)
		}
		own := a.remote.Target.PathFirst[0]
		decoy := "claude"
		body := "#!/bin/sh\necho 9.9.9 (an account's own copy)\n"
		if a.windows {
			decoy, body = "claude.cmd", "@echo 9.9.9 (an account's own copy)\r\n"
		}
		if err := os.MkdirAll(own, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(own, decoy), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := target.CheckHarnesses(context.Background(), a.request(tools)); err != nil {
			t.Errorf("the pinned copy beside a decoy in path_first: %v", err)
		}

		raised := a.toolSet(map[string]string{"claude": "2.0.0"})
		err := target.CheckHarnesses(context.Background(), a.request(raised))
		if err == nil || !strings.Contains(err.Error(), `runs as version "1.0.0", the pin is 2.0.0`) {
			t.Errorf("a harness at another version: %v", err)
		}

		pinned := filepath.Join(a.remote.Target.Folder, "tools", "npm", "bin", "claude")
		if a.windows {
			pinned = filepath.Join(a.remote.Target.Folder, "tools", "npm", "claude.cmd")
		}
		if err := os.Remove(pinned); err != nil {
			t.Fatal(err)
		}
		err = target.CheckHarnesses(context.Background(), a.request(tools))
		if err == nil || !strings.Contains(err.Error(), "outside") || !strings.Contains(err.Error(), own) {
			t.Errorf("a harness from the account's own folder: %v", err)
		}
	})
}

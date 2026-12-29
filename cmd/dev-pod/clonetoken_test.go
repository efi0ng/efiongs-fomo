package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/machinedir"
)

// With no App settings the clone is anonymous, and the reason is said once, naming the folder, so a private repository's failed
// clone is not left with only git's message.
func TestAnonymousClonesSayWhyOnce(t *testing.T) {
	dir := t.TempDir()
	var said []string
	tok := cloneTokenFrom(dir, nil, dir, func(s string) { said = append(said, s) })
	for range 2 {
		if token, err := tok(context.Background(), "owner/name"); token != "" || err != nil {
			t.Fatalf("%q, %v", token, err)
		}
	}
	if len(said) != 1 || !strings.Contains(said[0], "clones are anonymous") || !strings.Contains(said[0], dir) {
		t.Fatalf("said %q", said)
	}
}

// An App that is not the identity's stops the clone: it is never made anonymous instead.
func TestARefusedAppStopsTheClone(t *testing.T) {
	home := t.TempDir()
	folder, _ := machinedir.System{GOOS: runtime.GOOS, Getenv: machinedir.Lookup(runtime.GOOS, nil), Home: func() (string, error) { return home, nil }}.Secrets()
	os.MkdirAll(folder, 0o755)
	os.WriteFile(filepath.Join(folder, "settings.one.env"), []byte("GITHUB_AGENT_CLIENT_ID=Iv1.one\n"), 0o600)
	var said []string
	tok := cloneTokenFrom(home, []string{"FOMO_IDENTITY=one", "GITHUB_AGENT_CLIENT_ID=Iv1.other"}, home, func(s string) { said = append(said, s) })
	if _, err := tok(context.Background(), "owner/name"); err == nil || !strings.Contains(err.Error(), "identity one") || len(said) != 0 {
		t.Fatalf("%v, said %q", err, said)
	}
}

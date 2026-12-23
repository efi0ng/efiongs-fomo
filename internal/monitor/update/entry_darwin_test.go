//go:build darwin

package update

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/icon"
)

func TestSystemEntryWritesTheBundleWithItsIcon(t *testing.T) {
	app := filepath.Join(t.TempDir(), "Factory Monitor.app")
	install := SystemEntry().Make
	for range 2 { // the second install goes over the first
		if err := install(app, "/opt/monitor"); err != nil {
			t.Fatal(err)
		}
	}
	plist, err := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(plist), "<key>CFBundleIconFile</key><string>"+icon.IcnsName+"</string>") {
		t.Fatalf("Info.plist does not name %s:\n%s", icon.IcnsName, plist)
	}
	got, err := os.ReadFile(filepath.Join(app, "Contents", "Resources", icon.IcnsName))
	if err != nil || !bytes.Equal(got, icon.Icns) {
		t.Fatalf("the icon file in the bundle is not the embedded one (err %v)", err)
	}
	if _, err := os.Stat(filepath.Join(app, "Contents", "MacOS", "monitor")); err != nil {
		t.Fatal(err)
	}
}

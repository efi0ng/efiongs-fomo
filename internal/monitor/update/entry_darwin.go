//go:build darwin

package update

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/internal/monitor/icon"
)

const infoPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>Factory Monitor</string>
<key>CFBundleIdentifier</key><string>monitor.factory</string>
<key>CFBundleExecutable</key><string>monitor</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleIconFile</key><string>` + icon.IcnsName + `</string>
</dict></plist>
`

// SystemEntry is the app in the user's Applications folder: a bundle whose program starts the installed release, so it follows a swap.
func SystemEntry() Entry {
	sum := sha256.Sum256(append([]byte(infoPlist), icon.Icns...))
	return Entry{
		Stamp: hex.EncodeToString(sum[:6]), // a bundle an older build made, without this icon, is made again
		Path: func() (string, bool) {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", false
			}
			return filepath.Join(home, "Applications", "Factory Monitor.app"), true
		},
		Make: func(path, exe string) error {
			return writeBundle(path, exe)
		},
	}
}

func writeBundle(path, exe string) error {
	contents := filepath.Join(path, "Contents")
	dir := filepath.Join(contents, "MacOS")
	resources := filepath.Join(contents, "Resources")
	for _, d := range []string{dir, resources} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	// The icon first: a failed write must not leave an Info.plist that names a missing icon.
	if err := os.WriteFile(filepath.Join(resources, icon.IcnsName), icon.Icns, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(infoPlist), 0o644); err != nil {
		return err
	}
	script := "#!/bin/sh\nexec '" + strings.ReplaceAll(exe, "'", `'\''`) + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "monitor"), []byte(script), 0o755); err != nil {
		return err
	}
	// Finder and the Dock cache a bundle's icon by its modification time: touching it makes a Mac that had the app show the new one.
	now := time.Now()
	return os.Chtimes(path, now, now)
}

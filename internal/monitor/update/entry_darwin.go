//go:build darwin

package update

import (
	"os"
	"path/filepath"
	"strings"
)

const infoPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>Factory Monitor</string>
<key>CFBundleIdentifier</key><string>monitor.factory</string>
<key>CFBundleExecutable</key><string>monitor</string>
<key>CFBundlePackageType</key><string>APPL</string>
</dict></plist>
`

// SystemEntry is the app in the user's Applications folder: a bundle whose program starts the installed release, so it follows a swap.
func SystemEntry() Entry {
	return Entry{
		Path: func() (string, bool) {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", false
			}
			return filepath.Join(home, "Applications", "Factory Monitor.app"), true
		},
		Make: func(path, exe string) error {
			dir := filepath.Join(path, "Contents", "MacOS")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(path, "Contents", "Info.plist"), []byte(infoPlist), 0o644); err != nil {
				return err
			}
			script := "#!/bin/sh\nexec '" + strings.ReplaceAll(exe, "'", `'\''`) + "' \"$@\"\n"
			return os.WriteFile(filepath.Join(dir, "monitor"), []byte(script), 0o755)
		},
	}
}

// Package icon holds the Factory Monitor's icon: one drawing (fomo.svg) and the files made from it, shared by the window and the
// installer. The .ico (16 to 256 px) and the .icns (16 to 1024 px, with the 2x sizes) were packed once from PNGs rendered from the
// drawing, and cmd/monitor/rsrc_windows_amd64.syso (icon group 1) from the .ico; the .ico is kept only as their source.
package icon

import _ "embed"

// Icns is the Mac icon file: the app bundle's Resources/FactoryMonitor.icns and the running app's Dock icon.
//
//go:embed fomo.icns
var Icns []byte

// IcnsName is the file name of Icns inside the bundle, as Info.plist names it.
const IcnsName = "FactoryMonitor.icns"

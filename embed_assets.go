package tempodesk

import "embed"

//go:embed all:dist
var DistFS embed.FS

//go:embed assets/icon.png
var IconPNG []byte

//go:embed assets/tray-normal.png
var TrayNormalPNG []byte

//go:embed assets/tray-done.png
var TrayDonePNG []byte

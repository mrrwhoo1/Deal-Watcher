package assets

import _ "embed"

// IconPNG is the application icon (512x512 PNG), embedded in both OS builds.
//
//go:embed icon.png
var IconPNG []byte

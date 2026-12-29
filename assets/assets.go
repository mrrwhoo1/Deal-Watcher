package assets

import _ "embed"

// IconPNG is the application icon (512x512 PNG), embedded in both OS builds.
//
//go:embed icon.png
var IconPNG []byte

// GPLText is the full GNU General Public License v3.0 for Deal Watcher.
//
//go:embed gpl-3.0.txt
var GPLText string

// ThirdPartyLicenses lists bundled and indirect third-party components and
// their licence identifiers.
//
//go:embed third_party_licenses.txt
var ThirdPartyLicenses string

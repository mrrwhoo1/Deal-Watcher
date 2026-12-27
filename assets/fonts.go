package assets

import "embed"

//go:embed fonts/*.ttf
var fontFS embed.FS

// Font returns the regular or bold TTF bytes for a bundled font family key
// ("sans", "compact", "serif", "mono"), or nil if unavailable.
func Font(family string, bold bool) []byte {
	kind := "regular"
	if bold {
		kind = "bold"
	}
	b, err := fontFS.ReadFile("fonts/" + family + "-" + kind + ".ttf")
	if err != nil {
		return nil
	}
	return b
}

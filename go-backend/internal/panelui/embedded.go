//go:build panelui

package panelui

import (
	"embed"
	"io/fs"
)

//go:embed dist/index.html all:dist
var bundle embed.FS

func files() (fs.FS, error) {
	return fs.Sub(bundle, "dist")
}

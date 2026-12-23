//go:build !panelui

package panelui

import (
	"io/fs"
	"os"
)

func files() (fs.FS, error) {
	dir := os.Getenv("QINGZHOU_WEB_DIR")
	if dir == "" {
		return nil, nil
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return root.FS(), nil
}

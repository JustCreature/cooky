//go:build embedweb

package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

func files() (fs.FS, error) { return fs.Sub(dist, "dist") }

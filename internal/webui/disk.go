//go:build !embedweb

package webui

import (
	"io/fs"
	"os"
)

func files() (fs.FS, error) { return os.DirFS("internal/webui/dist"), nil }

// Package webui serves the exported web app. Release builds (tag "embedweb") carry the
// files inside the binary; "go run" and tests read them from disk.
package webui

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// Handler serves the exported web app.
func Handler() (http.Handler, error) {
	root, err := files()
	if err != nil {
		return nil, err
	}
	return handler(root), nil
}

func handler(root fs.FS) http.Handler {
	static := http.FileServerFS(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := fs.Stat(root, "index.html"); err != nil {
			http.Error(w, "The web app is not built yet. Run: make build-web", http.StatusServiceUnavailable)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if strings.HasPrefix(name, "_expo/static/") {
			// These names contain a content hash.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		static.ServeHTTP(w, r)
	})
}

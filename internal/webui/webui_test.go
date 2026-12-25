package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func get(t *testing.T, root fstest.MapFS, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler(root).ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
	return rec
}

func TestHandler(t *testing.T) {
	built := fstest.MapFS{
		"index.html":             {Data: []byte("<title>Kitchen Hub</title>")},
		"_expo/static/js/app.js": {Data: []byte("run()")},
	}
	for _, tc := range []struct {
		name, path, body, cache string
		root                    fstest.MapFS
		status                  int
	}{
		{name: "page is revalidated so updates arrive", root: built, path: "/", status: 200, body: "Kitchen Hub", cache: "no-cache"},
		{name: "hashed assets are cached", root: built, path: "/_expo/static/js/app.js", status: 200, body: "run()", cache: "public, max-age=31536000, immutable"},
		{name: "missing file", root: built, path: "/nope.png", status: 404},
		{name: "missing build explains itself", root: fstest.MapFS{}, path: "/", status: 503, body: "make build-web"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := get(t, tc.root, tc.path)
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.body) {
				t.Errorf("got %d %q", rec.Code, rec.Body)
			}
			if tc.cache != "" && rec.Header().Get("Cache-Control") != tc.cache {
				t.Errorf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
			}
		})
	}
}

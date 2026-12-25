package foodfacts_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/JustCreature/cooky/internal/foodfacts"
)

func TestPictureStaysOnTheirServers(t *testing.T) {
	picture := func(size int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, size)) }
	}
	elsewhere := httptest.NewServer(picture(10))
	defer elsewhere.Close()
	mux := http.NewServeMux()
	mux.HandleFunc("/small.jpg", picture(10))
	mux.HandleFunc("/huge.jpg", picture(5<<20+1))
	mux.Handle("/moved.jpg", http.RedirectHandler("/small.jpg", http.StatusFound))
	mux.Handle("/stolen.jpg", http.RedirectHandler(elsewhere.URL, http.StatusFound))
	theirs := httptest.NewServer(mux)
	defer theirs.Close()

	client := &foodfacts.Client{HTTP: theirs.Client(), BaseURL: theirs.URL}
	for address, problem := range map[string]string{
		theirs.URL + "/small.jpg":                 "",
		theirs.URL + "/moved.jpg":                 "",
		theirs.URL + "/stolen.jpg":                "unexpected host",
		theirs.URL + "/huge.jpg":                  "larger than",
		elsewhere.URL:                             "unexpected host",
		"http://images.openfoodfacts.org/a.jpg":   "unexpected host", // not encrypted
		"https://evilopenfoodfacts.org/small.jpg": "unexpected host",
	} {
		data, err := client.Picture(t.Context(), address)
		if problem == "" && (err != nil || len(data) != 10) {
			t.Errorf("%s = %d bytes, %v", address, len(data), err)
		}
		if problem != "" && (err == nil || !strings.Contains(err.Error(), problem)) {
			t.Errorf("%s = %v, want %q", address, err, problem)
		}
	}
}

package foodfacts_test

import (
	"fmt"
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

func TestHowMuchAPackageHolds(t *testing.T) {
	for entry, want := range map[string]string{
		`"quantity":"320g","product_quantity":"320","product_quantity_unit":"g"`:           "320 g, ? pcs of ?",
		`"quantity":"320 g (8 x 40 g)","product_quantity":320,"product_quantity_unit":"g"`: "320 g, 8 pcs of 40",
		`"quantity":"1 l","product_quantity":1000,"product_quantity_unit":"ml"`:            "1000 ml, ? pcs of ?",
		`"quantity":"1 l"`: "1000 ml, ? pcs of ?",
		`"product_quantity":"300","product_quantity_unit":"g"`: "300 g, ? pcs of ?",
		`"quantity":"750"`: "750 g, ? pcs of ?",
		`"quantity":"750","categories_tags":["en:beverages"]`: "750 ml, ? pcs of ?",
		`"quantity":"6"`:                                        "? g, ? pcs of ?",
		`"quantity":"1","product_quantity":1`:                   "? g, ? pcs of ?",
		`"quantity":"10 Stück","product_quantity":10`:           "? g, 10 pcs of ?",
		`"quantity":"320 g","serving_size":"1 Stück (40 g)"`:    "320 g, 8 pcs of 40",
		`"quantity":"320 g","serving_size":"40 g"`:              "320 g, ? pcs of ?", // maybe a piece, maybe half of one
		`"quantity":"320 g","serving_size":"100 g"`:             "320 g, ? pcs of ?",
		`"quantity":"320 g","serving_size":"2 pcs (60 g)"`:      "320 g, ? pcs of ?", // that would be 10.67 of them
		`"quantity":"10 Stück","serving_size":"1 Stück (60 g)"`: "600 g, 10 pcs of 60",
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprintf(w, `{"status":1,"product":{"product_name":"Something",%s,"nutriments":{}}}`, entry)
		}))
		found, err := (&foodfacts.Client{HTTP: server.Client(), BaseURL: server.URL}).Find(t.Context(), "4012345678901")
		server.Close()
		show := func(v *float64) string {
			if v == nil {
				return "?"
			}
			return fmt.Sprint(*v)
		}
		d := found.Draft
		if got := fmt.Sprintf("%s %s, %s pcs of %s", show(d.Package), d.DefaultUnit, show(d.Pieces), show(d.GramsPerPiece)); err != nil || got != want {
			t.Errorf("%s = %s, %v, want %s", entry, got, err, want)
		}
	}
}

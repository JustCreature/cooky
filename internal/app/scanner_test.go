package app_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/oned"

	"github.com/JustCreature/cooky/internal/domain"
)

const (
	misoCode    = "4012345678901" // Open Food Facts knows everything about it
	mysteryCode = "4012345678918" // Open Food Facts only knows its name
	unknownCode = "4012345678925"
)

// foodFacts answers like Open Food Facts.
func foodFacts(w http.ResponseWriter, r *http.Request) {
	picture := "http://" + r.Host + "/images/miso.jpg"
	switch strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v2/product/"), ".json") {
	case misoCode:
		_, _ = fmt.Fprintf(w, `{"status":1,"product":{"product_name":"Miso paste","product_name_de":"Misopaste","brands":"Arche, Other",
			"categories_tags":["en:condiments"],"image_front_url":%q,"nutriments":{"energy-kcal_100g":198,"proteins_100g":12.04,"fat_100g":6,"carbohydrates_100g":26}}}`, picture)
	case mysteryCode:
		_, _ = io.WriteString(w, `{"status":1,"product":{"product_name":"Oat drink","categories_tags":["en:dairies"],"nutriments":{}}}`)
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"status":0}`)
	}
}

// photo is a JPEG of 1200x900 pixels, with a barcode when digits are given.
func photo(t *testing.T, digits string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1200, 900))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	if digits != "" {
		code, err := oned.NewEAN13Writer().Encode(digits, gozxing.BarcodeFormat_EAN_13, 600, 300, nil)
		if err != nil {
			t.Fatal(err)
		}
		draw.Draw(img, image.Rect(300, 300, 900, 600), code, image.Point{}, draw.Src)
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, nil); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func scan(t *testing.T, k kitchen, digits string) domain.ScanResult {
	t.Helper()
	return call[domain.ScanResult](t, k, http.MethodPost, "/api/fridge/scan", map[string]any{"photo": photo(t, digits)})
}

const oatLabel = `{"found":true,"name":"Hafer Barista","barcode":"","category":"dairy","default_unit":"ml",
	"kcal_100g":59,"protein_100g":1,"fat_100g":3,"carbs_100g":6.6,"grams_per_piece":0}`

func TestScanningABarcode(t *testing.T) {
	k := start(t)
	k.remote.gemini.set("", map[string]int{"fast": 500}) // not needed
	found := scan(t, k, misoCode)
	if d := found.Draft; found.Source != "off" || d.Name != "Misopaste (Arche)" || d.Barcode != misoCode || d.Kcal != 198 || d.Protein != 12 {
		t.Fatalf("found = %+v", found)
	}
	code, picture := k.send(t, http.MethodGet, "/api/uploads/"+found.Draft.Image, nil)
	size, format, err := image.DecodeConfig(bytes.NewReader(picture))
	if code != 200 || err != nil || format != "jpeg" || size.Width != 600 || size.Height != 450 {
		t.Errorf("picture = %d, %s %dx%d, %v", code, format, size.Width, size.Height, err)
	}

	raw, _ := json.Marshal(found.Draft)
	body := map[string]any{"source": found.Source}
	_ = json.Unmarshal(raw, &body)
	saved := k.addProduct(t, body)
	path := fmt.Sprintf("/api/fridge/products/%d", saved.ID)
	call[any](t, k, http.MethodPatch, path+"/stock", map[string]any{"stock_status": "out"})
	if again := scan(t, k, misoCode); again.ProductID != saved.ID || again.Draft.StockStatus != "have" {
		t.Errorf("second scan = %+v, want the saved product", again)
	}

	call[any](t, k, http.MethodDelete, path, nil) // takes the picture with it
	if code, _ := k.send(t, http.MethodGet, "/api/uploads/"+found.Draft.Image, nil); code != 404 {
		t.Errorf("picture of a deleted product = %d, want 404", code)
	}
}

func TestScanningANutritionTable(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(oatLabel, nil)
	label := scan(t, k, "")
	if d := label.Draft; label.Source != "gemini" || d.Name != "Hafer Barista" || d.DefaultUnit != "ml" || d.Carbs != 6.6 || d.GramsPerPiece != nil {
		t.Errorf("label = %+v", label)
	}
	if !strings.Contains(k.remote.gemini.asked, "image/jpeg") {
		t.Error("Gemini did not get the photo")
	}
	// The database knows the name, the label has the numbers.
	if both := scan(t, k, mysteryCode); both.Draft.Name != "Oat drink" || both.Draft.Kcal != 59 || both.Draft.Barcode != mysteryCode {
		t.Errorf("combined = %+v", both)
	}
	if unknown := scan(t, k, unknownCode); unknown.Draft.Barcode != unknownCode || unknown.Draft.Name != "Hafer Barista" {
		t.Errorf("unknown barcode = %+v", unknown)
	}
	k.remote.gemini.set("", map[string]int{"fast": 503})
	if name := scan(t, k, mysteryCode); name.Draft.Name != "Oat drink" || name.Source != "off" {
		t.Errorf("without Gemini = %+v", name)
	}
}

func TestScannerRefusals(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(`{"found":false,"name":"","barcode":""}`, nil)
	huge := photo(t, "")
	copy(huge[bytes.Index(huge, []byte{0xFF, 0xC0})+5:], []byte{0xFF, 0xFF, 0xFF, 0xFF}) // claims 65535x65535 pixels
	for name, tc := range map[string]struct {
		path string
		body map[string]any
		code int
		text string
	}{
		"not a picture":       {"/api/fridge/scan", map[string]any{"photo": []byte("hello")}, 422, "not a JPEG"},
		"decompression bomb":  {"/api/uploads", map[string]any{"photo": huge}, 422, "too large"},
		"nothing on it":       {"/api/fridge/scan", map[string]any{"photo": photo(t, "")}, 422, "no product recognised"},
		"unknown barcode":     {"/api/fridge/barcode", map[string]any{"barcode": unknownCode}, 404, "nutrition table"},
		"path in the picture": {"/api/fridge/products", map[string]any{"image": "../../kitchen.db"}, 422, "pattern"},
	} {
		if code, body := k.send(t, http.MethodPost, tc.path, tc.body); code != tc.code || !strings.Contains(string(body), tc.text) {
			t.Errorf("%s = %d %s", name, code, body)
		}
	}
	if code, _ := k.send(t, http.MethodGet, "/api/uploads/..%2F..%2Fkitchen.db", nil); code != 404 {
		t.Errorf("path traversal = %d, want 404", code)
	}
}

func TestEstimatingNutrition(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(`{"found":true,"name":"Lemon","barcode":"","category":"produce","default_unit":"pcs",
		"kcal_100g":29,"protein_100g":1.1,"fat_100g":0.3,"carbs_100g":9.3,"grams_per_piece":85}`, nil)
	got := call[domain.ScanResult](t, k, http.MethodPost, "/api/fridge/estimate", map[string]any{"name": "Lemon"})
	if got.Draft.GramsPerPiece == nil || *got.Draft.GramsPerPiece != 85 || got.Draft.Kcal != 29 {
		t.Errorf("estimate = %+v", got.Draft)
	}
	if models := strings.Join(k.remote.gemini.models, ","); models != "fast" {
		t.Errorf("estimated by %s, want the fast model", models)
	}
}

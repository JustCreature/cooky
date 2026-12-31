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
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/oned"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/repo"
	"github.com/JustCreature/cooky/internal/service"
)

const (
	misoCode     = "4012345678901" // Open Food Facts knows everything about it
	mysteryCode  = "4012345678918" // Open Food Facts only knows its name
	unknownCode  = "4012345678925"
	sizelessCode = "4012345678932" // Open Food Facts knows the nutrition, but not how much is in the package
	bareCode     = "4012345678949" // Open Food Facts has no picture of it
	pictureCode  = "4012345678956" // Open Food Facts has a picture of it, but no nutrition
	fiberCode    = "4012345678963" // Open Food Facts only knows its name and its fiber
	nonsenseCode = "4012345678970" // Open Food Facts has impossible values
	carbsCode    = "4012345678987" // Open Food Facts counts the fiber among the carbs
	wrapsCode    = "4012345678994" // Open Food Facts knows its weight, but not how many are in the bag
	front        = "front"         // a photo that is red and has no barcode
)

// foodFacts answers like Open Food Facts.
func foodFacts(w http.ResponseWriter, r *http.Request) {
	picture := "http://" + r.Host + "/images/miso.jpg"
	size := ""
	if slices.Contains(strings.Split(r.URL.Query().Get("fields"), ","), "quantity") {
		size = `"product_quantity":"300","product_quantity_unit":"g",`
	}
	switch strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v2/product/"), ".json") {
	case pictureCode:
		_, _ = fmt.Fprintf(w, `{"status":1,"product":{"product_name":"Oat milk","image_front_url":%q,"nutriments":{}}}`, picture)
	case bareCode:
		_, _ = fmt.Fprint(w, `{"status":1,"product":{"product_name":"Crackers",`+size+`"nutriments":{"energy-kcal_100g":440,"proteins_100g":10,"fat_100g":12,"carbohydrates_100g":70}}}`)
	case misoCode:
		_, _ = fmt.Fprintf(w, `{"status":1,"product":{"product_name":"Miso paste","product_name_de":"Misopaste","brands":"Arche, Other",`+size+`
			"categories_tags":["en:condiments"],"image_front_url":%q,"nutriments":{"energy-kcal_100g":198,"proteins_100g":12.04,"fat_100g":6,"carbohydrates_100g":26,"fiber_100g":"4.9"}}}`, picture)
	case sizelessCode:
		_, _ = io.WriteString(w, `{"status":1,"product":{"product_name":"Frische Vollmilch","brands":"Weihenstephan","categories_tags":["en:dairies"],
			"nutriments":{"energy-kcal_100g":64,"proteins_100g":3.4,"fat_100g":3.5,"carbohydrates_100g":4.7}}}`)
	case fiberCode:
		_, _ = fmt.Fprint(w, `{"status":1,"product":{"product_name":"Bran","nutriments":{"fiber_100g":40}}}`)
	case nonsenseCode:
		_, _ = fmt.Fprint(w, `{"status":1,"product":{"product_name":"Bran","nutriments":{"energy-kcal_100g":300,"proteins_100g":60,"fat_100g":50,"carbohydrates_100g":10,"fiber_100g":40}}}`)
	case carbsCode:
		_, _ = fmt.Fprint(w, `{"status":1,"product":{"product_name":"Bran","nutriments":{"energy-kcal_100g":300,"proteins_100g":15,"fat_100g":5,"carbohydrates_100g":65,"fiber_100g":40}}}`)
	case wrapsCode:
		_, _ = fmt.Fprint(w, `{"status":1,"product":{"product_name":"Wraps","quantity":"320g","product_quantity":"320","product_quantity_unit":"g","serving_size":"100 g",
			"nutriments":{"energy-kcal_100g":298,"proteins_100g":8.1,"fat_100g":6.2,"carbohydrates_100g":51}}}`)
	case mysteryCode:
		_, _ = io.WriteString(w, `{"status":1,"product":{"product_name":"Oat drink","categories_tags":["en:dairies"],"nutriments":{}}}`)
	default:
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"status":0}`)
	}
}

var photos sync.Map // by barcode, because drawing them takes time and all tests need the same ones

// photo is a JPEG of 1200x900 pixels, with a barcode when digits are given.
func photo(t *testing.T, digits string) []byte {
	t.Helper()
	if known, ok := photos.Load(digits); ok {
		return bytes.Clone(known.([]byte)) // some tests damage it
	}
	img := image.NewRGBA(image.Rect(0, 0, 1200, 900))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	switch digits {
	case "":
	case front:
		draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{200, 0, 0, 255}), image.Point{}, draw.Src)
	default:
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
	photos.Store(digits, bytes.Clone(out.Bytes()))
	return out.Bytes()
}

func scan(t *testing.T, k kitchen, digits string) domain.ScanResult {
	t.Helper()
	return call[domain.ScanResult](t, k, http.MethodPost, "/api/fridge/scan", map[string]any{"photo": photo(t, digits)})
}

const oatLabel = `{"found":true,"name":"Hafer Barista","barcode":"","category":"dairy","default_unit":"ml",
	"kcal_100g":59,"protein_100g":1,"fat_100g":3,"carbs_100g":6.6,"grams_per_piece":0,"basis":"label","confidence":97}`

func TestScanningABarcode(t *testing.T) {
	k := start(t)
	k.remote.gemini.set("", down(500)) // not needed
	found := scan(t, k, misoCode)
	if d := found.Draft; found.Source != "off" || sure(found.Origin) != 85 || d.Name != "Misopaste (Arche)" || d.Barcode != misoCode || d.Kcal != 198 || d.Protein != 12 {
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
	if d := label.Draft; label.Source != "label" || sure(label.Origin) != 95 || d.Name != "Hafer Barista" || d.DefaultUnit != "ml" || d.Carbs != 6.6 || d.GramsPerPiece != nil {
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
	k.remote.gemini.set("", down(503))
	if name := scan(t, k, mysteryCode); name.Draft.Name != "Oat drink" || name.Source != "shopping" || name.Confidence != nil {
		t.Errorf("without Gemini = %+v", name)
	}
}

func TestScannerRefusals(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(`{"found":false,"name":"","barcode":""}`, nil)
	huge := photo(t, "")
	copy(huge[bytes.Index(huge, []byte{0xFF, 0xC0})+5:], []byte{0xFF, 0xFF, 0xFF, 0xFF}) // claims 65535x65535 pixels
	flat := photo(t, "")
	copy(flat[bytes.Index(flat, []byte{0xFF, 0xC0})+5:], []byte{0, 0, 0, 0})
	for name, tc := range map[string]struct {
		path string
		body map[string]any
		code int
		text string
	}{
		"not a picture":       {"/api/fridge/scan", map[string]any{"photo": []byte("hello")}, 422, "not a JPEG"},
		"decompression bomb":  {"/api/uploads", map[string]any{"photo": huge}, 422, "too large"},
		"no pixels":           {"/api/uploads", map[string]any{"photo": flat}, 422, "empty"},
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

func TestUnusedPicturesAreRemovedAfterADay(t *testing.T) {
	k := start(t)
	upload := func(age time.Duration) string {
		name := call[struct{ Name string }](t, k, http.MethodPost, "/api/uploads", map[string]any{"photo": photo(t, "")}).Name
		taken := k.clock.Now().Add(-age)
		for _, file := range []string{name, strings.Replace(name, ".jpg", "-large.jpg", 1)} {
			if err := os.Chtimes(filepath.Join(k.dir, "uploads", file), taken, taken); err != nil {
				t.Fatal(err)
			}
		}
		return name
	}
	exists := func(name string) bool {
		small, _ := k.send(t, http.MethodGet, "/api/uploads/"+name, nil)
		large, _ := k.send(t, http.MethodGet, "/api/uploads/"+name+"?large=true", nil)
		if small != large {
			t.Errorf("one size = %d, the other %d", small, large)
		}
		return small == 200
	}
	used, unused, fresh := upload(48*time.Hour), upload(25*time.Hour), upload(23*time.Hour)
	uploads := service.NewUploads(filepath.Join(k.dir, "uploads"), repo.NewSystem(k.conn), k.clock.Now)
	if err := uploads.RemoveUnused(t.Context()); err != nil || !exists(used) || !exists(unused) {
		t.Errorf("err = %v; an empty database looks like a lost one, so nothing may be removed", err)
	}
	tofu := product("Tofu", "have")
	tofu["image"] = used
	k.addProduct(t, tofu)
	k.runJobs(t)
	eventually(t, "the unused picture is removed", func() bool { return !exists(unused) })
	if !exists(used) || !exists(fresh) {
		t.Errorf("a picture in use (%v) or a new one (%v) was removed", exists(used), exists(fresh))
	}

	k.addProduct(t, product("Miso", "have"))
	old := upload(25 * time.Hour)
	_ = k.conn.Close()
	if err := uploads.RemoveUnused(t.Context()); err == nil || !exists(old) {
		t.Errorf("err = %v; without the list of used pictures nothing may be removed", err)
	}
}

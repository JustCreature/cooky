package app_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

func (k kitchen) photosOf(t *testing.T, name string) []domain.ProductPhoto {
	t.Helper()
	p := k.known(t, name)
	photos := call[[]domain.ProductPhoto](t, k, http.MethodGet, fmt.Sprintf("/api/fridge/products/%d/photos", p.ID), nil)
	if len(photos) != p.Photos {
		t.Errorf("%s has %d photos and says %d", name, len(photos), p.Photos)
	}
	for _, photo := range photos {
		if photo.IsMain != (photo.Name == p.Image) {
			t.Errorf("%s shows %s, but %+v", name, p.Image, photo)
		}
	}
	return photos
}

// purchase sends an album of what was bought.
func (k kitchen) purchase(t *testing.T, album string, photos ...[]byte) {
	t.Helper()
	for i, photo := range photos {
		message := map[string]any{"media_group_id": album, "photo": []any{map[string]any{"file_id": k.remote.addPhoto(photo)}}}
		if i == 0 {
			message["caption"] = "/fridge"
		}
		k.remote.telegram.send(partnerA, message)
	}
}

func crackers(photos string) table {
	return table{name: "Crackers", size: "200 g", kcal: 450, protein: 7, fat: 18, carbs: 64, photos: photos, number: 0}
}

// People send the barcode, the nutrition table and the front, in any order.
func TestAllPhotosOfAPackageStayWithIt(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.sees(crackers("2,1"))
	k.purchase(t, "1", photo(t, bareCode), scene(t, 1, 1280, 960, 80), photo(t, front))
	k.waitForMessage(t, "Crackers")
	photos := k.photosOf(t, "Crackers")
	if len(photos) != 3 || !k.isRed(t, "Crackers") {
		t.Fatalf("photos = %+v, want all three, and the front as the main one", photos)
	}
	for _, p := range photos {
		if _, large := k.send(t, http.MethodGet, "/api/uploads/"+p.Name+"?large=true", nil); !p.HasLarge || len(large) < 5000 {
			t.Errorf("nobody can read the label on %+v", p)
		}
	}

	// Next time, some of the photos are the same, and one is new.
	k.sees(crackers("2,1"))
	k.purchase(t, "2", photo(t, bareCode), scene(t, 1, 1280, 960, 60), scene(t, 2, 1280, 960, 80))
	k.waitForMessage(t, "Crackers (400 g)")
	if again := k.photosOf(t, "Crackers"); len(again) != 4 || !k.isRed(t, "Crackers") {
		t.Errorf("photos = %+v, want only one more, behind the front", again)
	}
}

func TestTheFrontReplacesTheSideWithTheBarcode(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.sees(crackers("0"))
	k.purchase(t, "1", photo(t, bareCode))
	k.waitForMessage(t, "Crackers (200 g)")
	if photos := k.photosOf(t, "Crackers"); len(photos) != 1 || !photos[0].IsMain {
		t.Fatalf("photos = %+v, want the only one", photos)
	}
	k.sees(crackers("1,0"))
	k.purchase(t, "2", photo(t, bareCode), photo(t, front))
	k.waitForMessage(t, "Crackers (400 g)")
	photos := k.photosOf(t, "Crackers")
	if len(photos) != 2 || !photos[1].IsMain {
		t.Fatalf("photos = %+v, want the front before the barcode", photos)
	}

	// What a person has chosen stays, whatever comes.
	path := fmt.Sprintf("/api/fridge/products/%d/photos/%d", k.known(t, "Crackers").ID, photos[0].ID)
	call[any](t, k, http.MethodPut, path+"/main", nil)
	k.purchase(t, "3", photo(t, bareCode), scene(t, 3, 1280, 960, 80))
	k.waitForMessage(t, "Crackers (600 g)")
	if photos = k.photosOf(t, "Crackers"); len(photos) != 3 || !photos[0].IsMain {
		t.Errorf("photos = %+v, want what a person has chosen", photos)
	}
}

// The mandarins once had the picture of the carrots next to them.
func TestAPhotoOfSeveralProductsIsNobodysMainPicture(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	loose := func(name, photos string) table {
		return table{name: name, kcal: 45, protein: 1, carbs: 10, basis: "estimate", confidence: 85, photos: photos, number: -1}
	}
	k.sees(loose("Carrots", "0"), loose("Mandarins", "0,1"))
	k.purchase(t, "1", scene(t, 1, 1280, 960, 80), scene(t, 2, 1280, 960, 80))
	k.waitForMessage(t, "In the fridge now")
	both, mandarins := k.photosOf(t, "Carrots"), k.photosOf(t, "Mandarins")
	if len(both) != 1 || both[0].IsMain || len(mandarins) != 2 || mandarins[0].Name != both[0].Name || !mandarins[1].IsMain {
		t.Errorf("carrots = %+v, mandarins = %+v, want the shared photo with both, but in front of none", both, mandarins)
	}
	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/fridge/products/%d", k.known(t, "Mandarins").ID), nil)
	for name, want := range map[string]int{both[0].Name: 200, mandarins[1].Name: 404} {
		for _, size := range []string{"", "?large=true"} {
			if code, _ := k.send(t, http.MethodGet, "/api/uploads/"+name+size, nil); code != want {
				t.Errorf("%s%s after the mandarins = %d, want %d: the carrots still need theirs", name, size, code, want)
			}
		}
	}
}

// Old photos from the chat came later than the products.
func TestAddingPhotos(t *testing.T) {
	k := start(t)
	body := product("Tofu", "have")
	body["image"] = call[map[string]string](t, k, http.MethodPost, "/api/uploads", map[string]any{"photo": scene(t, 1, 1280, 960, 80)})["name"]
	path := fmt.Sprintf("/api/fridge/products/%d/photos", k.addProduct(t, body).ID)
	if err := os.Remove(filepath.Join(k.dir, "uploads", strings.Replace(body["image"].(string), ".jpg", "-large.jpg", 1))); err != nil { // as before there were large ones
		t.Fatal(err)
	}
	if _, err := k.conn.ExecContext(t.Context(), "UPDATE product_photos SET fingerprint = NULL, fit = 1"); err != nil {
		t.Fatal(err)
	}
	if photos := k.photosOf(t, "Tofu"); len(photos) != 1 || photos[0].HasLarge {
		t.Fatalf("photos = %+v, want only the small picture", photos)
	}
	add := func(seed int) domain.ProductPhoto {
		t.Helper()
		return call[domain.ProductPhoto](t, k, http.MethodPost, path, map[string]any{"photo": scene(t, seed, 1200, 900, 70)})
	}
	second := add(2) // nobody has ever chosen the old one, and it still stays in front
	if photos := k.photosOf(t, "Tofu"); len(photos) != 2 || !photos[0].IsMain {
		t.Errorf("photos = %+v, want the new one behind the old one", photos)
	}
	if same := add(1); same.Name != body["image"] || !same.IsMain || !same.HasLarge {
		t.Errorf("the same photo = %+v, want the one that is there, now also large", same)
	}
	third := add(3)
	if again := add(2); again.ID != second.ID || second.IsMain || third.IsMain || !second.HasLarge {
		t.Errorf("added = %+v, %+v and again %+v", second, third, again)
	}
	call[any](t, k, http.MethodPut, fmt.Sprintf("%s/%d/main", path, third.ID), nil)
	if photos := k.photosOf(t, "Tofu"); len(photos) != 3 || !photos[2].IsMain {
		t.Errorf("photos = %+v, want the third one in front", photos)
	}
	call[any](t, k, http.MethodDelete, fmt.Sprintf("%s/%d", path, third.ID), nil)
	if photos := k.photosOf(t, "Tofu"); len(photos) != 2 || !photos[0].IsMain || k.files() != 2 {
		t.Errorf("photos = %+v and %d files, want another one in front", photos, k.files())
	}

	other := fmt.Sprintf("/api/fridge/products/%d/photos", k.addProduct(t, product("Rice", "have")).ID)
	first := call[domain.ProductPhoto](t, k, http.MethodPost, other, map[string]any{"photo": scene(t, 4, 1200, 900, 70)})
	if !first.IsMain {
		t.Error("the first photo of a product is not its picture")
	}
	picture := map[string]any{"photo": photo(t, "")}
	for name, c := range map[string]struct {
		method, path string
		body         any
		code         int
	}{
		"add to nothing":        {http.MethodPost, "/api/fridge/products/99/photos", picture, 404},
		"photos of nothing":     {http.MethodGet, "/api/fridge/products/99/photos", nil, 404},
		"no picture":            {http.MethodPost, path, map[string]any{"photo": []byte("hello")}, 422},
		"delete another one":    {http.MethodDelete, fmt.Sprintf("%s/%d", path, first.ID), nil, 404},
		"choose another one":    {http.MethodPut, fmt.Sprintf("%s/%d/main", path, first.ID), nil, 404},
		"a picture that is not": {http.MethodPatch, strings.TrimSuffix(path, "/photos"), map[string]any{"image": strings.Repeat("0", 32) + ".jpg"}, 422},
	} {
		if code, answer := k.send(t, c.method, c.path, c.body); code != c.code {
			t.Errorf("%s = %d %s, want %d", name, code, answer, c.code)
		}
	}
	if n := k.files(); n != 3 {
		t.Errorf("%d files, want no photo without a product", n)
	}
}

func TestTheScannedPhotoIsSavedWithTheProduct(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(crackers("0").String(), nil)
	seen := scan(t, k, misoCode)
	if len(seen.Photos) != 1 || seen.Draft.Image == "" {
		t.Fatalf("scan = %+v, want its photo and the picture of Open Food Facts", seen)
	}
	body := product("Miso", "have")
	body["barcode"], body["image"], body["photos"] = misoCode, seen.Draft.Image, seen.Photos
	miso := k.addProduct(t, body)
	if photos := k.photosOf(t, "Miso"); len(photos) != 2 || !photos[0].IsMain || photos[1].Name != seen.Photos[0] {
		t.Errorf("photos = %+v, want the picture of Open Food Facts first", photos)
	}

	// Without a picture of Open Food Facts, the scanned photo is the picture, and the answer says so.
	name := call[map[string]string](t, k, http.MethodPost, "/api/uploads", map[string]any{"photo": scene(t, 7, 1200, 900, 80)})["name"]
	tofu := product("Tofu", "have")
	tofu["photos"] = []string{name}
	if p := k.addProduct(t, tofu); p.Image != name || p.Photos != 1 {
		t.Errorf("answer = picture %q and %d photos, want %q and 1", p.Image, p.Photos, name)
	}
	if miso.Photos != 2 {
		t.Errorf("answer = %d photos, want 2", miso.Photos)
	}

	// A form that was open for longer does not know the new main picture, and says nothing about it.
	delete(body, "image")
	body["photos"] = []string{call[map[string]string](t, k, http.MethodPost, "/api/uploads", map[string]any{"photo": scene(t, 5, 1200, 900, 80)})["name"]}
	call[any](t, k, http.MethodPut, fmt.Sprintf("/api/fridge/products/%d", miso.ID), body)
	if photos := k.photosOf(t, "Miso"); len(photos) != 3 || !photos[0].IsMain {
		t.Errorf("photos = %+v, want one more", photos)
	}
}

func TestTheAssistantKeepsThePhotosOfWhatWasEaten(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.operate(plan(t, "Logged.", 0, ate("person1", "Biscuits", 100, `,"barcode":"`+unknownCode+`","image":3,"photos":[2,3,9]`)))
	k.photograph(t, "I ate this", "1", unknownCode, "", front)
	k.waitForMessage(t, "to 101: Logged.")
	photos := k.photosOf(t, "Biscuits")
	if len(photos) != 3 || !k.isRed(t, "Biscuits") {
		t.Errorf("photos = %+v, want all three, also the barcode that the assistant forgot", photos)
	}

	// It can also forget all of them.
	k.operate(plan(t, "Logged it, too.", 0, strings.Replace(ate("person1", "Rusks", 100, `,"barcode":"`+mysteryCode+`"`), "breakfast", "lunch", 1)))
	k.photograph(t, "And this", "2", "", mysteryCode)
	k.waitForMessage(t, "to 101: Logged it, too.")
	if photos := k.photosOf(t, "Rusks"); len(photos) != 1 || !photos[0].IsMain {
		t.Errorf("photos = %+v, want the one with the barcode", photos)
	}
	// Or think of photos that nobody has sent.
	k.operate(plan(t, "Logged without one.", 0, strings.Replace(ate("person1", "Rusks", 50, `,"barcode":"`+mysteryCode+`","image":1,"photos":[1]`), "breakfast", "dinner", 1)))
	k.remote.telegram.receive(partnerA, "and I ate 50 g more")
	k.waitForMessage(t, "to 101: Logged without one.")
	if n := len(k.entries(t)); n != 3 {
		t.Errorf("%d diary entries, want 3", n)
	}
	if strings.Contains(k.seen(), "/api/fridge/products/{id}/photos") {
		t.Error("the assistant may delete photos that it does not see")
	}
}

// With an action, the assistant only says which photo shows the front. The app finds the other ones.
func TestAnActionKeepsAllPhotosOfAPackage(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	eaten := func(food, meal, barcode, photo string) string {
		return fmt.Sprintf(`{"do":"eat","food":%q,"meal":%q,"person1":"100 g","again":false,"values":{"of":"100 g","kcal":450,"protein":7,"fat":18,"carbs":63,"source":"label","confidence":95},
			"package":{"barcode":%q,"photo":%q,"holds":"300 g"}}`, food, meal, barcode, photo)
	}
	k.operate(`{"actions":[` + eaten("Biscuits", "breakfast", unknownCode, "3") + `],"reply":"","rest":""}`)
	k.photograph(t, "I ate 100 g of this", "1", unknownCode, "", front)
	k.waitForMessage(t, "The fridge says now: have, 200 g.")
	if photos := k.photosOf(t, "Biscuits"); len(photos) != 3 || !k.isRed(t, "Biscuits") {
		t.Errorf("photos = %+v, want all three, and the front as the main picture", photos)
	}

	// Of two packages, each gets the front and the side with its barcode.
	k.operate(`{"actions":[` + eaten("Rusks", "lunch", mysteryCode, "1") + "," + eaten("Biscuits", "lunch", unknownCode, "9") + `],"reply":"","rest":""}`)
	k.photograph(t, "And 100 g of both for lunch", "2", front, mysteryCode, "")
	k.waitForMessage(t, "Rusks")
	if photos := k.photosOf(t, "Rusks"); len(photos) != 2 {
		t.Errorf("photos = %+v, want the front and the barcode", photos)
	}
	if photos := k.photosOf(t, "Biscuits"); len(photos) != 3 {
		t.Errorf("photos = %+v, want the same as before", photos)
	}
}

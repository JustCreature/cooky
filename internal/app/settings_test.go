package app_test

import (
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

func (k kitchen) speak(t *testing.T, language string) {
	t.Helper()
	call[any](t, k, http.MethodPut, "/api/settings", map[string]any{"language": language})
}

func TestRecipesAndGoodsAreInTheLanguageOfTheHousehold(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(ramenJSON(t), nil)
	expect := func(about string, want ...string) {
		t.Helper()
		question := k.remote.gemini.askedAbout(about)
		for _, part := range want {
			if !strings.Contains(question, part) {
				t.Errorf("%q: Gemini was not told %q", about, part)
			}
		}
	}
	if got := call[domain.Settings](t, k, http.MethodGet, "/api/settings", nil); got.Language != "en" {
		t.Errorf("language = %q, want English until someone chooses another one", got.Language)
	}
	call[domain.Recipe](t, k, http.MethodPost, "/api/recipes/generate", map[string]any{"wish": "хочу сырники"})
	expect("хочу сырники", "The whole recipe is in English", "always in English", "supermarkets in Germany sell")

	for code, name := range map[string]string{
		"de": "German", "ru": "Russian", "uk": "Ukrainian", "es": "Spanish", "fr": "French", "it": "Italian", "pl": "Polish", "tr": "Turkish",
	} {
		k.speak(t, code)
		call[domain.Recipe](t, k, http.MethodPost, "/api/recipes/generate", map[string]any{"wish": "ramen in " + code})
		expect("ramen in "+code, "The whole recipe is in "+name)
	}
	if code, _ := k.send(t, http.MethodPut, "/api/settings", map[string]any{"language": "xx"}); code != 422 {
		t.Errorf("unknown language = %d, want 422", code)
	}

	k.speak(t, "it")
	k.runJobs(t)
	k.remote.gemini.when("Classify a message", shoppingIntent)
	k.remote.gemini.when("Update a household", `{"bought_ids":[],"restock":[],"bought_extra":[],"stock":[],"add":[{"name":"Latte","quantity":"","category":"dairy"}]}`)
	k.remote.telegram.receive(partnerA, "нужно молоко")
	k.waitForMessage(t, "to 101: 🛒 Added to the list: Latte")
	expect("Update a household", "always in Italian", "Never replace what somebody has eaten, has at home, or asks to buy")

	k.remote.gemini.when("Classify a message", `{"kind":"other","text":""}`)
	k.remote.gemini.when("You are the assistant of Kitchen Hub", `{"calls":[],"final":false,"read_messages":0,"reply":"Ciao!"}`)
	k.remote.telegram.receive(partnerA, "привет")
	k.waitForMessage(t, "to 101: Ciao!") // whatever language people write in
	expect("You are the assistant of Kitchen Hub", "always in Italian", "Always answer in Italian", "Answer this message in Italian")
}

func TestIngredientsFindTheirProductInAnotherLanguage(t *testing.T) {
	k := start(t)
	milk := k.addProduct(t, product("Frische Vollmilch 3,5 % (Weihenstephan)", "have"))
	eggs := k.addProduct(t, product("Eggs", "have"))
	k.remote.gemini.set(fmt.Sprintf(`{"title":"Pancakes","servings":2,"est_total_sec":1200,"steps":[{"title":"Whisk"}],"ingredients":[
		{"name":"Whole milk","amount":300,"unit":"ml","store_category":"dairy","product_id":%d},
		{"name":"eggs","amount":2,"unit":"pcs","store_category":"protein","product_id":0},
		{"name":"Flour","amount":200,"unit":"g","store_category":"pantry","product_id":99}]}`, milk.ID), nil)
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes/generate", map[string]any{"wish": "pancakes"})

	if question := k.remote.gemini.askedAbout("pancakes"); !strings.Contains(question, fmt.Sprintf("%d: Frische Vollmilch 3,5 %% (Weihenstephan) (have)", milk.ID)) {
		t.Error("Gemini does not know the products of the fridge")
	}
	got := recipe.Ingredients
	if got[0].Name != "Whole milk" || got[0].ProductID == nil || *got[0].ProductID != milk.ID {
		t.Errorf("milk = %+v, want the English name with the German product", got[0])
	}
	if got[1].ProductID == nil || *got[1].ProductID != eggs.ID {
		t.Errorf("eggs = %+v, want the product with the same name", got[1])
	}
	if got[2].ProductID != nil {
		t.Errorf("flour = %+v, want no product, because 99 does not exist", got[2])
	}
}

func TestProductsThatArriveLaterAreFoundByTheirName(t *testing.T) {
	k := start(t)
	draft := maps.Clone(ramen)
	draft["ingredients"] = []map[string]any{
		{"name": "Творог (Magerquark)", "amount": 500, "unit": "g", "store_category": "dairy"},
		{"name": "яйца", "amount": 2, "unit": "pcs", "store_category": "protein"},
		{"name": "Paprika", "amount": 1, "unit": "pcs", "store_category": "produce"},
	}
	recipe := call[domain.Recipe](t, k, http.MethodPost, "/api/recipes", draft)
	quark, eggs := k.addProduct(t, product("Magerquark (Milbona)", "have")), k.addProduct(t, product("Яйца", "have"))
	k.addProduct(t, product("Paprika (edelsüß)", "have")) // the powder, not the vegetable
	got := call[domain.Recipe](t, k, http.MethodGet, fmt.Sprintf("/api/recipes/%d", recipe.ID), nil).Ingredients
	if got[0].ProductID == nil || *got[0].ProductID != quark.ID || got[1].ProductID == nil || *got[1].ProductID != eggs.ID || got[2].ProductID != nil {
		t.Errorf("ingredients = %+v, want the quark, the eggs and no paprika", got)
	}
}

func TestRecipesFromVideosGetTheNameOfTheDish(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(ramenJSON(t), nil)
	k.runJobs(t)
	k.recipeFrom(t, k.addLink(t, "https://www.youtube.com/watch?v=dQw4w9WgXcQ").ID)
	question := k.remote.gemini.askedAbout("cooking video")
	for _, want := range []string{"The whole recipe is in English", "Never use the title of a video", "often advertising"} {
		if !strings.Contains(question, want) {
			t.Errorf("Gemini was not told %q", want)
		}
	}
}

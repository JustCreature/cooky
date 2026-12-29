package app_test

import (
	"bytes"
	"cmp"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

// scene is a photo that looks like no other one. With another width it is a crop of the same photo, with another height a smaller copy.
func scene(t *testing.T, seed, width, height, quality int) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			column, row := (2*x-width+20*height)*6/(2*height), y*6/height
			img.SetGray(x, y, color.Gray{Y: byte((seed*7919 + column*104729 + row*1299709) * 2654435761 >> 16)}) //nolint:gosec // any brightness will do
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// told lists the memories as "date from: text [photo] (description)".
func (k kitchen) told(t *testing.T) string {
	t.Helper()
	var out []string
	for _, m := range call[[]domain.Memory](t, k, http.MethodGet, "/api/memories", nil) {
		line := cmp.Or(m.EventDate, "someday") + " " + cmp.Or(m.From, "nobody") + ": " + strings.ReplaceAll(m.Text, "\n", " / ")
		if m.Photo != "" {
			line += " [photo]"
		}
		if m.Description != "" {
			line += " (" + m.Description + ")"
		}
		out = append(out, line)
	}
	slices.Sort(out)
	return strings.Join(out, "\n")
}

func (k kitchen) names(t *testing.T) {
	t.Helper()
	for person, name := range map[string]string{"person1": "Alex", "person2": "Kim"} {
		call[any](t, k, http.MethodPut, "/api/household/"+person+"/name", map[string]any{"name": name})
	}
}

func (k kitchen) expectMemories(t *testing.T, when, want string) {
	t.Helper()
	eventually(t, when, func() bool { return strings.Count(k.told(t), "\n") == strings.Count(want, "\n") })
	if got := k.told(t); got != want {
		t.Errorf("%s =\n%s\nwant\n%s", when, got, want)
	}
}

func TestTheSamePhotoIsOneMemory(t *testing.T) {
	const lake, ramen, posts, post = 1, 2, "/your_instagram_activity/media/posts_1.json", "/media/posts/202407/1.jpg"
	k := start(t)
	k.names(t)
	k.remote.gemini.when("Describe this photo", `{"text":"A bowl on a table.","writing":"","date":""}`)
	k.library(t, map[string][]byte{
		"Album/2024-07-10 lake.jpg":   scene(t, lake, 1200, 900, 90),
		"Album/2024-07-20 ramen.jpg":  scene(t, ramen, 1200, 900, 90),
		"instagram-alex-2024" + posts: onePost("media/posts/202407/1.jpg", "We swam through the whole lake"), // on 15 July
		"instagram-alex-2024" + post:  scene(t, lake, 600, 600, 60),
		"Kim" + posts:                 onePost("media/posts/202407/1.jpg", "I watched from the shore"),
		"Kim" + post:                  scene(t, lake, 500, 500, 50),
	})
	stop := k.runJobs(t)
	both := "2024-07-10 Alex & Kim: We swam through the whole lake / I watched from the shore [photo]"
	k.expectMemories(t, "two photos, one of them three times", both+"\n2024-07-20 nobody: A bowl on a table. [photo]")
	if n, files := k.remote.gemini.questions(), k.files(); n != 1 || files != 2 {
		t.Errorf("Gemini described %d photos and %d pictures are stored, want only the ramen, and 2", n, files)
	}

	// Another export comes later. Its caption goes before what Gemini has seen.
	k.library(t, map[string][]byte{
		"instagram-kim" + posts: onePost("media/posts/202407/1.jpg", "The best ramen of our lives"), "instagram-kim" + post: scene(t, ramen, 640, 640, 70),
	})
	stop()
	stop = k.runJobs(t)
	eventually(t, "the caption", func() bool { return strings.Contains(k.told(t), "of our lives") })
	k.expectMemories(t, "the caption of an old photo", both+"\n2024-07-15 Kim: The best ramen of our lives / A bowl on a table. [photo]")

	// The story of the day knows who has written it.
	k.remote.gemini.when("Memory of the Day", `{"story":"You two and the lake"}`)
	call[any](t, k, http.MethodGet, "/api/memories/today", nil)
	if asked := k.remote.gemini.askedAbout("Memory of the Day"); !strings.Contains(asked, "comes from Alex \\u0026 Kim") && !strings.Contains(asked, "comes from Kim") {
		t.Errorf("Gemini was not told whose memory it is: %s", asked)
	}

	// What somebody has deleted does not come back with the next copy, unless they add it themselves.
	for _, m := range call[[]domain.Memory](t, k, http.MethodGet, "/api/memories", nil) {
		call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/memories/%d", m.ID), nil)
	}
	k.library(t, map[string][]byte{"Album/lake again.jpg": scene(t, lake, 800, 600, 80)})
	stop()
	k.runJobs(t)
	eventually(t, "the copy", func() bool { return strings.Contains(k.readFiles(t), "lake again.jpg") })
	if got := k.told(t); got != "" {
		t.Errorf("deleted memories came back: %s", got)
	}
	for _, text := range []string{"The lake", "It was cold"} {
		call[domain.Memory](t, k, http.MethodPost, "/api/memories/photo", map[string]any{"photo": scene(t, lake, 1000, 750, 80), "text": text})
	}
	if got := k.told(t); got != "someday nobody: It was cold / The lake [photo]" || k.files() != 1 {
		t.Errorf("added by hand = %s, %d pictures", got, k.files())
	}
}

func TestFilesWithManyTexts(t *testing.T) {
	k := start(t)
	k.names(t)
	notes := func(texts ...string) []byte {
		return fmt.Appendf(nil, "\xef\xbb\xbf"+`{"description":"Notes of alex","texts":["%s"]}`, strings.Join(texts, `","`))
	}
	k.library(t, map[string][]byte{
		"notes.json":     notes("We got lost in Lisbon", "2023-05-06 The cat ate the cake", " ", "2023-99-99 is no day"),
		"Kim/diary.JSON": []byte(`{"texts":["I found a cactus"]}`),
		"trip.json":      []byte(`{"description":"Kims Notizen","texts":["Der Zug war weg"]}`),
		"together.json":  []byte(`{"description":"Alex and Kim","texts":["We moved in"]}`),
		// None of these are for us, and none of them stops the others.
		"Album/IMG_1.jpg.json": []byte(`{"title":"IMG_1.jpg"}`), "half.json": []byte(`{"texts":["We`), "list.json": []byte(`["a text"]`), "numbers.json": []byte(`{"texts":[1,2]}`),
		"mixed.json": []byte(`{"texts":["Only half of this file is right",3]}`),
	})
	stop := k.runJobs(t)
	first := `2023-05-06 Alex: 2023-05-06 The cat ate the cake (Notes of alex)
someday Alex: 2023-99-99 is no day (Notes of alex)
someday Alex: We got lost in Lisbon (Notes of alex)
someday Kim: Der Zug war weg (Kims Notizen)
someday Kim: I found a cactus
someday nobody: We moved in (Alex and Kim)`
	k.expectMemories(t, "the texts", first)

	for _, m := range call[[]domain.Memory](t, k, http.MethodGet, "/api/memories", nil) {
		if m.Text == "We moved in" {
			call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/memories/%d", m.ID), nil)
		}
	}
	first = first[:strings.LastIndex(first, "\n")]
	k.library(t, map[string][]byte{
		"notes.json":      notes("We got lost in Lisbon", "The cat is fine"), // somebody has added a text
		"Copy/notes.json": notes("We got lost in Lisbon"), "together2.json": []byte(`{"texts":["We moved in"]}`), "last.txt": []byte("The end"),
	})
	k.touch(t, "notes.json", 0)
	stop()
	k.runJobs(t)
	eventually(t, "the next round", func() bool {
		return strings.Contains(k.told(t), "The cat is fine") && strings.Contains(k.told(t), "The end")
	})
	lines := append(strings.Split(first, "\n"), "someday Alex: The cat is fine (Notes of alex)", "someday nobody: The end")
	slices.Sort(lines)
	k.expectMemories(t, "only the new text", strings.Join(lines, "\n"))
}

func TestANameWithoutLettersIsInNoText(t *testing.T) {
	k := start(t)
	for person, name := range map[string]string{"person1": "🦊", "person2": "Kim"} {
		call[any](t, k, http.MethodPut, "/api/household/"+person+"/name", map[string]any{"name": name})
	}
	k.library(t, map[string][]byte{
		"Kim/diary.json": []byte(`{"texts":["I found a cactus"]}`),
		"trip.json":      []byte(`{"description":"Kim's notes","texts":["We missed the train"]}`),
		"🦊/den.json":     []byte(`{"texts":["It rained"]}`),
	})
	k.runJobs(t)
	k.expectMemories(t, "the texts", `someday Kim: I found a cactus
someday Kim: We missed the train (Kim's notes)
someday 🦊: It rained`)
}

func TestMemoriesFromTelegramKnowWhoseTheyAre(t *testing.T) {
	k := start(t)
	k.names(t)
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "/memory We painted the kitchen")
	k.waitForMessage(t, "to 101: I will remember that.")
	k.expectMemories(t, "the note", "someday Alex: We painted the kitchen")
}

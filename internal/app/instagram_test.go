package app_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/JustCreature/cooky/internal/domain"
)

const (
	instagramPosts = `[
		{"media":[{"uri":"media/posts/202407/lake.jpg","creation_timestamp":1721000000,"title":""},{"uri":"media/posts/202407/lake2.jpg","creation_timestamp":1721000000}],
		 "title":"Unser erster Urlaub am Gardasee war sch\u00c3\u00b6n","creation_timestamp":1721000100},
		{"media":[{"uri":"media/posts/202301/ramen.jpg","creation_timestamp":1673000000,"title":"\u00f0\u009f\u008d\u009c yummy"}]},
		{"media":[{"uri":"media/posts/202302/dance.mp4","creation_timestamp":1676000000,"title":"We danced through the whole kitchen"}]},
		{"media":[{"uri":"media/posts/202302/silent.mp4","creation_timestamp":1676000000,"title":""}]}]`
	instagramStories = `{"ig_stories":[{"uri":"media/stories/202408/goose.jpg","creation_timestamp":1723000000,"title":"The day the goose burned down"}]}`
	instagramChat    = `{"messages":[{"photos":[{"uri":"your_instagram_activity/messages/inbox/friend/photos/secret.jpg","creation_timestamp":1600000000}],"content":"a secret"}]}`
)

// memories returns all memories, one line for each.
func (k kitchen) memories(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, m := range call[[]domain.Memory](t, k, http.MethodGet, "/api/memories", nil) {
		line := m.EventDate + " " + strings.ReplaceAll(m.Text, "\n", " / ")
		if m.Photo != "" {
			line += " [photo]"
		}
		out = append(out, strings.TrimSpace(line))
	}
	slices.Sort(out)
	return out
}

func onePost(file, caption string) []byte {
	return fmt.Appendf(nil, `[{"media":[{"uri":%q,"creation_timestamp":1721000000,"title":%q}]}]`, file, caption)
}

func TestInstagramExportBecomesMemories(t *testing.T) {
	k := start(t)
	k.remote.gemini.set("", down(503))
	picture := photo(t, "")
	k.library(t, map[string][]byte{
		"instagram-alex/your_instagram_activity/media/posts_1.json":                       []byte(instagramPosts),
		"instagram-alex/your_instagram_activity/media/stories.json":                       []byte(instagramStories),
		"instagram-alex/your_instagram_activity/media/profile_photos.json":                []byte(`{"ig_profile_picture":[{"uri":"media/other/old-me.jpg","creation_timestamp":1500000000,"title":"This is what I looked like"}]}`),
		"instagram-alex/your_instagram_activity/media/recently_deleted_content.json":      []byte(`[{"media":[{"uri":"media/other/oops.jpg","creation_timestamp":1500000000,"title":"I should not have posted this"}]}]`),
		"instagram-alex/media/other/old-me.jpg":                                           picture,
		"instagram-alex/media/other/oops.jpg":                                             picture,
		"instagram-alex/your_instagram_activity/messages/inbox/friend/message_1.json":     []byte(instagramChat),
		"instagram-alex/your_instagram_activity/messages/inbox/friend/photos/secret.jpg":  picture,
		"instagram-alex/media/posts/202407/lake.jpg":                                      picture,
		"instagram-alex/media/posts/202407/lake2.jpg":                                     picture,
		"instagram-alex/media/posts/202302/dance.mp4":                                     []byte("video"),
		"instagram-alex/media/posts/202302/silent.mp4":                                    []byte("video"),
		"instagram-alex/media/profile/me.jpg":                                             picture,
		"instagram-alex/ads.txt":                                                          []byte("Advertisers who know you"),
		"instagram-alex-part-2/media/posts/202301/ramen.jpg":                              picture, // large exports come in several parts
		"instagram-alex-part-2/media/stories/202408/goose.jpg":                            picture,
		"instagram-alex-part-2/your_instagram_activity/messages/inbox/friend/another.jpg": picture,
		"vacation.txt": []byte("We got lost in Lisbon"),
	})
	memories := func() []string { return k.memories(t) }
	want := []string{
		"2023-02-10 We danced through the whole kitchen", // a video is only its caption
		"2024-07-15 Unser erster Urlaub am Gardasee war schön [photo]",
		"2024-08-07 The day the goose burned down [photo]",
		"We got lost in Lisbon", // is not held up by the photo that needs Gemini
	}
	stop := k.runJobs(t)
	eventually(t, "the import without Gemini", func() bool { return len(memories()) == len(want) && k.remote.gemini.questions() > 0 })
	if got := memories(); !slices.Equal(got, want) {
		t.Errorf("memories =\n%s", strings.Join(got, "\n"))
	}

	k.remote.gemini.set(`{"text":"A bowl of ramen on a wooden table.","writing":"","date":""}`, nil)
	stop()
	k.runJobs(t) // the next round
	eventually(t, "the photo with hardly any text", func() bool { return len(memories()) == len(want)+1 })
	if got := memories()[0]; got != "2023-01-06 🍜 yummy / A bowl of ramen on a wooden table. [photo]" {
		t.Errorf("short caption = %q", got)
	}
	if read := k.readFiles(t); strings.Contains(read, "messages") || strings.Contains(read, "profile") || strings.Contains(read, "lake2") {
		t.Errorf("read files = %s", read)
	}
	if n := k.remote.gemini.questions(); n != 1 {
		t.Errorf("Gemini saw %d photos, want 1", n)
	}
}

func TestExportsNextToEachOther(t *testing.T) {
	k := start(t)
	picture := photo(t, "")
	k.library(t, map[string][]byte{
		"alex/your_instagram_activity/media/posts_1.json": onePost("media/posts/202407/1.jpg", "Alex swims through the whole lake"),
		"alex/media/posts/202407/1.jpg":                   picture,
		"sam/your_instagram_activity/media/posts_1.json":  onePost("media/posts/202407/1.jpg", "Sam sleeps through the whole trip"),
		"sam/media/posts/202407/1.jpg":                    picture,
		// This one was unzipped right into the folder.
		"your_instagram_activity/media/posts_1.json": onePost("media/posts/202407/2.jpg", "Together we got lost in the hills"),
		"media/posts/202407/2.jpg":                   picture,
		"files/no-data.txt":                          []byte("You have no data in this section"),
		"your_topics/no-data.txt":                    []byte("You have no data in this section"),
		"vacation/diary.txt":                         []byte("We got lost in Lisbon"),
	})
	k.runJobs(t)
	eventually(t, "the diary", func() bool { return strings.Contains(k.readFiles(t), "diary.txt") })
	want := []string{
		"2024-07-15 Alex swims through the whole lake [photo]", "2024-07-15 Sam sleeps through the whole trip [photo]",
		"2024-07-15 Together we got lost in the hills [photo]", "We got lost in Lisbon",
	}
	if got := k.memories(t); !slices.Equal(got, want) {
		t.Errorf("memories =\n%s", strings.Join(got, "\n"))
	}
}

func TestPhotosFromIPhonesCanBeConverted(t *testing.T) {
	k := start(t)
	k.library(t, map[string][]byte{
		"ig/your_instagram_activity/media/posts_1.json": onePost("media/posts/202407/1.heic", "The cat ate the whole cake at once"),
		"ig/media/posts/202407/1.heic":                  []byte("HEIC"),
		"zebra.txt":                                     []byte("We saw a zebra"),
	})
	stop := k.runJobs(t)
	eventually(t, "the last file", func() bool { return strings.Contains(k.readFiles(t), "zebra.txt") })
	if got := k.readFiles(t); got != "ig/media/posts/202407/1.heic zebra.txt" { // reported once
		t.Errorf("read files = %s", got)
	}
	k.library(t, map[string][]byte{"ig/media/posts/202407/1.jpg": photo(t, "")})
	stop()
	k.runJobs(t) // the next round
	eventually(t, "the converted photo", func() bool { return len(k.memories(t)) == 2 })
	if got := k.memories(t)[0]; got != "2024-07-15 The cat ate the whole cake at once [photo]" {
		t.Errorf("memory = %q", got)
	}
}

func TestAShortCaptionIsEnoughWhenGeminiSeesNothing(t *testing.T) {
	for name, answer := range map[string]string{"nothing to see": `{"text":"","writing":"","date":""}`, "refused": blocked} {
		t.Run(name, func(t *testing.T) {
			k := start(t)
			k.remote.gemini.set(answer, nil)
			k.library(t, map[string][]byte{
				"ig/your_instagram_activity/media/posts_1.json": onePost("media/posts/202407/1.jpg", "Sunset"),
				"ig/media/posts/202407/1.jpg":                   photo(t, ""),
			})
			k.runJobs(t)
			eventually(t, "the photo", func() bool { return k.readFiles(t) != "" })
			if got := k.memories(t); !slices.Equal(got, []string{"2024-07-15 Sunset [photo]"}) {
				t.Errorf("memories = %q", got)
			}
		})
	}
}

package app_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

// ytdlpScript stands in for yt-dlp. It writes the files that the real one writes, or fails like it.
const ytdlpScript = `#!/bin/sh
for link; do :; done # the last argument
while [ "$1" != "--output" ]; do shift; done
dir=$(dirname "$2")
case "$link" in
*private*) echo "ERROR: login required" >&2; exit 1 ;;
esac
printf 'reel video data' > "$dir/video.mp4"
cp "$(dirname "$0")/thumb.jpg" "$dir/video.jpg"
printf '{"title":"Video by chef","description":"Garlic toast\\nWith butter"}' > "$dir/video.info.json"
`

func fakeYTDLP(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "thumb.jpg"), photo(t, ""), 0o600); err != nil {
		t.Fatal(err)
	}
	command := filepath.Join(dir, "yt-dlp")
	if err := os.WriteFile(command, []byte(ytdlpScript), 0o700); err != nil {
		t.Fatal(err)
	}
	return command
}

func (k kitchen) media(t *testing.T) []domain.MediaDrop {
	t.Helper()
	return call[[]domain.MediaDrop](t, k, http.MethodGet, "/api/media", nil)
}

func (k kitchen) addLink(t *testing.T, link string) domain.MediaDrop {
	t.Helper()
	return call[domain.MediaDrop](t, k, http.MethodPost, "/api/media", map[string]any{"url": link})
}

// files counts the stored videos and pictures.
func (k kitchen) files() int {
	videos, _ := os.ReadDir(filepath.Join(k.dir, "media"))
	pictures, _ := os.ReadDir(filepath.Join(k.dir, "uploads"))
	return len(videos) + len(pictures)
}

// drop returns one video from the list.
func (k kitchen) drop(t *testing.T, id int64) domain.MediaDrop {
	t.Helper()
	for _, drop := range k.media(t) {
		if drop.ID == id {
			return drop
		}
	}
	t.Fatalf("video %d is missing", id)
	return domain.MediaDrop{}
}

// recipeFrom has a recipe written from a video and waits for it. The jobs must be running.
func (k kitchen) recipeFrom(t *testing.T, id int64) domain.Recipe {
	t.Helper()
	call[any](t, k, http.MethodPost, fmt.Sprintf("/api/media/%d/recipe", id), nil)
	eventually(t, "the recipe", func() bool { return k.drop(t, id).RecipeID != nil })
	return call[domain.Recipe](t, k, http.MethodGet, fmt.Sprintf("/api/recipes/%d", *k.drop(t, id).RecipeID), nil)
}

func TestRecipesFromVideosAreWrittenInTheBackground(t *testing.T) {
	k := start(t)
	k.remote.gemini.set("", map[string]int{"first": 500, "second": 500})
	id := k.addLink(t, "https://www.youtube.com/watch?v=dQw4w9WgXcQ").ID
	path := fmt.Sprintf("/api/media/%d/recipe", id)
	if state := k.drop(t, id); state.Recipe != "none" || state.RecipeID != nil {
		t.Errorf("new video = %+v", state)
	}
	call[any](t, k, http.MethodPost, path, nil)
	if state := k.drop(t, id).Recipe; state != "queued" { // what a screen sees after a reload
		t.Errorf("state = %q, want queued", state)
	}
	if code, body := k.send(t, http.MethodPost, path, nil); code != 409 || !strings.Contains(string(body), "already being written") {
		t.Errorf("second tap = %d %s, want 409", code, body)
	}

	k.runJobs(t) // the queue is in the database, so a restart continues it
	eventually(t, "the failure", func() bool { return k.drop(t, id).Recipe == "failed" })
	if state := k.drop(t, id); !strings.Contains(state.RecipeError, "Gemini is overloaded") {
		t.Errorf("reason = %q", state.RecipeError)
	}
	k.remote.gemini.set(ramenJSON(t), nil)
	recipe := k.recipeFrom(t, id)
	if state := k.drop(t, id); state.Recipe != "none" || state.RecipeError != "" {
		t.Errorf("after the recipe = %+v", state)
	}
	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/recipes/%d", recipe.ID), nil)
	if state := k.drop(t, id); state.RecipeID != nil {
		t.Errorf("the video still knows the deleted recipe %d", *state.RecipeID)
	}
}

func TestTwoPeopleWantTheSameRecipe(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(ramenJSON(t), nil)
	k.remote.gemini.gate = make(chan struct{})
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "/cook https://youtu.be/dQw4w9WgXcQ")
	k.remote.telegram.receive(partnerB, "/cook https://youtu.be/dQw4w9WgXcQ")
	eventually(t, "the first question", func() bool { return k.remote.gemini.waiting.Load() == 1 })
	k.waitForMessage(t, "to 102: Writing the recipe")
	time.Sleep(time.Second) // nothing shows when the second person waits for the same recipe
	close(k.remote.gemini.gate)
	k.waitForMessage(t, "to 101: Spicy Miso Ramen")
	k.waitForMessage(t, "to 102: Spicy Miso Ramen")
	if list := call[[]domain.RecipeSummary](t, k, http.MethodGet, "/api/recipes", nil); len(list) != 1 {
		t.Errorf("%d recipes, want 1", len(list))
	}
}

func TestYouTubeLinkFromTelegramBecomesARecipe(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(ramenJSON(t), nil)
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "look at this https://youtu.be/dQw4w9WgXcQ?si=x yummy")
	k.waitForMessage(t, "to 101: Miso Ramen · J-Kitchen is on the Media tab.")
	k.addLink(t, "https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=5") // the same video

	drops := k.media(t)
	if len(drops) != 1 {
		t.Fatalf("%d videos, want 1", len(drops))
	}
	drop := drops[0]
	if drop.VideoID != "dQw4w9WgXcQ" || drop.Sender != "Alex" || drop.Caption != "look at this  yummy" || drop.Thumbnail == "" {
		t.Errorf("drop = %+v", drop)
	}
	recipe := k.recipeFrom(t, drop.ID)
	if recipe.SourceType != "youtube" || recipe.SourceURL != "https://www.youtube.com/watch?v=dQw4w9WgXcQ" {
		t.Errorf("source = %q %q", recipe.SourceType, recipe.SourceURL)
	}
	if !strings.Contains(k.remote.gemini.asked, `"fileUri":"https://www.youtube.com/watch?v=dQw4w9WgXcQ"`) {
		t.Errorf("Gemini did not get the video: %.300s", k.remote.gemini.asked)
	}
}

func TestReelIsDownloadedAndPlayed(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(ramenJSON(t), nil)
	drop := k.addLink(t, "https://www.instagram.com/chef.name/reels/Cx_1-a/?igsh=tracking")
	if drop.URL != "https://www.instagram.com/reel/Cx_1-a/" || drop.Download != "queued" {
		t.Errorf("drop = %+v", drop)
	}
	video := fmt.Sprintf("/api/media/%d/video", drop.ID)
	if code, _ := k.send(t, http.MethodGet, video, nil); code != 404 {
		t.Errorf("video before the download = %d, want 404", code)
	}
	if code, body := k.send(t, http.MethodPost, fmt.Sprintf("/api/media/%d/recipe", drop.ID), nil); code != 409 {
		t.Errorf("recipe before the download = %d %s, want 409", code, body)
	}
	k.runJobs(t) // the queue is in the database, so a restart continues it
	eventually(t, "the download", func() bool { return k.media(t)[0].HasVideo })
	drop = k.media(t)[0]
	if drop.Title != "Garlic toast" || drop.Caption != "Garlic toast\nWith butter" || drop.Thumbnail == "" || drop.Download != "none" {
		t.Errorf("after the download = %+v", drop)
	}
	code, part := k.roundTrip(t, http.MethodGet, video, nil, http.Header{"Range": {"bytes=5-9"}})
	if code != http.StatusPartialContent || string(part) != "video" {
		t.Errorf("range = %d %q", code, part)
	}
	k.recipeFrom(t, drop.ID)
	if !strings.Contains(k.remote.gemini.asked, "video/mp4") || !strings.Contains(k.remote.gemini.asked, "With butter") {
		t.Error("Gemini did not get the video and its caption")
	}

	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/media/%d", drop.ID), nil)
	if n := k.files(); n != 0 {
		t.Errorf("%d files are left", n)
	}
}

func TestFinishedDownloadIsKeptWhenTheServerStops(t *testing.T) {
	k := start(t)
	k.addLink(t, "https://www.instagram.com/reel/Cx_1-a/")
	writing, err := k.conn.BeginTx(t.Context(), nil) // the download has to wait before it can be saved
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = writing.Rollback() }()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		k.app.Run(ctx)
	}()
	eventually(t, "the video and its picture", func() bool { return k.files() == 2 })
	stop()
	_ = writing.Rollback()
	<-stopped
	if drop := k.media(t)[0]; !drop.HasVideo || drop.Thumbnail == "" || drop.Download != "none" || k.files() != 2 {
		t.Errorf("after the stop = %+v with %d files", drop, k.files())
	}
}

func TestDownloadThatCannotBeSavedLeavesNoFiles(t *testing.T) {
	k := start(t)
	k.addLink(t, "https://www.instagram.com/reel/Cx_1-a/")
	if _, err := k.conn.ExecContext(t.Context(), `CREATE TRIGGER full BEFORE UPDATE ON media_drops
		BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	k.runJobs(t)
	eventually(t, "the files to be removed", func() bool {
		_, err := os.Stat(filepath.Join(k.dir, "uploads")) // the picture is stored after the video
		return err == nil && k.files() == 0
	})
	if drop := k.media(t)[0]; drop.Download != "queued" {
		t.Errorf("drop = %+v, want it back in the queue", drop)
	}
}

func TestSameLinkTwiceAtTheSameTime(t *testing.T) {
	k := start(t)
	k.remote.together = &sync.WaitGroup{}
	k.remote.together.Add(2)
	var senders sync.WaitGroup
	for range 2 {
		senders.Go(func() {
			code, body := k.send(t, http.MethodPost, "/api/media", map[string]any{"url": "https://youtu.be/dQw4w9WgXcQ"})
			if code != 201 || !strings.Contains(string(body), `"id":1,`) {
				t.Errorf("add = %d %s", code, body)
			}
		})
	}
	senders.Wait()
	if drops := k.media(t); len(drops) != 1 || k.files() != 1 {
		t.Errorf("%d videos with %d files, want one with its picture", len(drops), k.files())
	}
}

func TestCommandsMayContainLinks(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(ramenJSON(t), nil)
	k.runJobs(t)
	k.remote.telegram.receive(partnerA, "/task check https://youtu.be/dQw4w9WgXcQ")
	k.waitForMessage(t, "Added to the kitchen tasks: check https://youtu.be/dQw4w9WgXcQ")
	if drops := k.media(t); len(drops) != 0 {
		t.Errorf("the task was saved as %+v", drops)
	}
	k.remote.telegram.receive(partnerA, "/cook https://youtu.be/dQw4w9WgXcQ")
	k.waitForMessage(t, "Spicy Miso Ramen is on the kitchen screen")
	if recipe := call[domain.Recipe](t, k, http.MethodGet, "/api/recipes/1", nil); recipe.SourceType != "youtube" {
		t.Errorf("source = %q, want the video", recipe.SourceType)
	}
	k.remote.telegram.receive(partnerA, "/cook https://www.instagram.com/reel/private/") // not downloaded yet, or failed
	k.waitForMessage(t, "Turn it into a recipe there when it has been downloaded.")
}

func TestFailedDownloadCanBeRetried(t *testing.T) {
	k := start(t)
	drop := k.addLink(t, "https://www.instagram.com/reel/private/")
	k.runJobs(t)
	failed := func() bool { return k.media(t)[0].Download == "failed" }
	eventually(t, "the failure", failed)
	retry := fmt.Sprintf("/api/media/%d/retry", drop.ID)
	call[any](t, k, http.MethodPost, retry, nil)
	eventually(t, "the second failure", failed)
	if code, body := k.send(t, http.MethodPost, fmt.Sprintf("/api/media/%d/recipe", drop.ID), nil); code != 422 {
		t.Errorf("recipe without a video = %d %s", code, body)
	}
}

func TestVideoAndScreenshotFromTelegram(t *testing.T) {
	k := start(t)
	k.remote.gemini.set(ramenJSON(t), nil)
	k.runJobs(t)
	k.remote.telegram.send(partnerB, map[string]any{
		"caption": "Matcha tiramisu", "video": map[string]any{"file_id": "video", "mime_type": "video/mp4", "file_size": 100, "thumbnail": map[string]any{"file_id": "photo"}},
	})
	k.waitForMessage(t, "to 102: Matcha tiramisu is on the Media tab.")
	k.remote.telegram.send(partnerB, map[string]any{
		"caption": "Garlic confit\n1 kg garlic", "photo": []any{map[string]any{"file_id": "small"}, map[string]any{"file_id": "photo"}},
	})
	k.waitForMessage(t, "to 102: Garlic confit is on the Media tab.")
	k.remote.telegram.send(partnerB, map[string]any{"video": map[string]any{"file_id": "video", "file_size": 30 << 20}})
	k.waitForMessage(t, "up to 20 MB")
	k.remote.telegram.send(partnerA, map[string]any{ // Telegram did not tell the size
		"video": map[string]any{"file_id": "huge", "thumbnail": map[string]any{"file_id": "photo"}},
	})
	k.waitForMessage(t, "to 101: Sorry, that did not work: save video: invalid: Telegram bots can only receive files up to 20 MB")
	if n := k.files(); n != 3 {
		t.Errorf("%d files, want one video and two pictures", n)
	}

	drops := k.media(t)
	if len(drops) != 2 || drops[0].HasVideo || !drops[1].HasVideo || drops[0].Thumbnail == "" || drops[1].Thumbnail == "" {
		t.Fatalf("drops = %+v", drops)
	}
	if _, video := k.send(t, http.MethodGet, fmt.Sprintf("/api/media/%d/video", drops[1].ID), nil); string(video) != "telegram video" {
		t.Errorf("video = %q", video)
	}
	k.recipeFrom(t, drops[0].ID)
	if !strings.Contains(k.remote.gemini.asked, "image/jpeg") || !strings.Contains(k.remote.gemini.asked, "1 kg garlic") {
		t.Error("Gemini did not get the screenshot and its caption")
	}
}

func TestOtherLinksAreRefused(t *testing.T) {
	k := start(t)
	for _, link := range []string{
		"https://example.com/reel/abc/", "https://www.instagram.com/chef.name/", "https://instagram.com.evil.example/reel/abc/",
		"https://www.instagram.com/reel/--exec=rm/x/", "file:///etc/passwd",
	} {
		if code, body := k.send(t, http.MethodPost, "/api/media", map[string]any{"url": link}); code != 422 {
			t.Errorf("%s = %d %s", link, code, body)
		}
	}
}

// youTube answers like the public parts of YouTube.
func (f *remote) youTube(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/oembed" {
		if f.together != nil {
			f.together.Done()
			f.together.Wait()
		}
		_, _ = io.WriteString(w, `{"title":"Miso Ramen","author_name":"J-Kitchen"}`)
		return
	}
	_, _ = w.Write(f.photo)
}

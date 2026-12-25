package app_test

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	recipe := call[domain.Recipe](t, k, http.MethodPost, fmt.Sprintf("/api/media/%d/recipe", drop.ID), nil)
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
	call[domain.Recipe](t, k, http.MethodPost, fmt.Sprintf("/api/media/%d/recipe", drop.ID), nil)
	if !strings.Contains(k.remote.gemini.asked, "video/mp4") || !strings.Contains(k.remote.gemini.asked, "With butter") {
		t.Error("Gemini did not get the video and its caption")
	}

	call[any](t, k, http.MethodDelete, fmt.Sprintf("/api/media/%d", drop.ID), nil)
	for _, dir := range []string{"media", "uploads"} {
		if files, _ := os.ReadDir(filepath.Join(k.dir, dir)); len(files) != 0 {
			t.Errorf("%s still has %d files", dir, len(files))
		}
	}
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

	drops := k.media(t)
	if len(drops) != 2 || drops[0].HasVideo || !drops[1].HasVideo || drops[0].Thumbnail == "" || drops[1].Thumbnail == "" {
		t.Fatalf("drops = %+v", drops)
	}
	if _, video := k.send(t, http.MethodGet, fmt.Sprintf("/api/media/%d/video", drops[1].ID), nil); string(video) != "telegram video" {
		t.Errorf("video = %q", video)
	}
	call[domain.Recipe](t, k, http.MethodPost, fmt.Sprintf("/api/media/%d/recipe", drops[0].ID), nil)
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
		_, _ = io.WriteString(w, `{"title":"Miso Ramen","author_name":"J-Kitchen"}`)
		return
	}
	_, _ = w.Write(f.photo)
}

package app_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// fileStore is the part of Google that keeps large files. It looks through a file before anybody can ask about it.
type fileStore struct {
	mu      sync.Mutex
	kept    map[string]int // name to size
	deleted int
	looks   int
	state   string // at the end, or empty for a file that is fine
}

func (s *fileStore) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	w.Header().Set("Content-Type", "application/json")
	file := func(name, state string) map[string]any {
		return map[string]any{"name": name, "uri": "https://google.example/" + name, "mimeType": "video/mp4", "state": state}
	}
	switch command := r.Header.Get("X-Goog-Upload-Command"); {
	case command == "start":
		w.Header().Set("X-Goog-Upload-Url", "https://google.example/upload/v1beta/bytes")
		_, _ = io.WriteString(w, "{}")
	case s.state == "refused" && command != "":
		w.Header().Set("X-Goog-Upload-Status", "final")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, `{"error":{"code":500,"message":"no"}}`)
	case command == "upload":
		s.kept[""] += len(body)
		w.Header().Set("X-Goog-Upload-Status", "active")
		_, _ = io.WriteString(w, "{}")
	case command != "": // the last part of it
		name := "files/" + fmt.Sprint(s.deleted+1)
		s.kept[name] = s.kept[""] + len(body)
		delete(s.kept, "")
		w.Header().Set("X-Goog-Upload-Status", "final")
		_ = json.NewEncoder(w).Encode(map[string]any{"file": file(name, "PROCESSING")})
	case r.Method == http.MethodGet:
		s.looks++
		state := "ACTIVE"
		if s.state != "" {
			state = s.state
		}
		_ = json.NewEncoder(w).Encode(file(strings.TrimPrefix(r.URL.Path, "/v1beta/"), state))
	case r.Method == http.MethodDelete:
		delete(s.kept, strings.TrimPrefix(r.URL.Path, "/v1beta/"))
		s.deleted++
		_, _ = io.WriteString(w, "{}")
	}
}

func (s *fileStore) become(state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = state
}

// expect compares how many files were there, and that none is left.
func (s *fileStore) expect(t *testing.T, files int) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deleted != files || len(s.kept) != 0 {
		t.Errorf("Google had %d files and still has %v, want %d and none", s.deleted, s.kept, files)
	}
}

// A longer reel was left out without a word, and its recipe came from the caption.
func TestALargeReelIsWatched(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.remote.gemini.set(ramenJSON(t), nil)
	id := k.addLink(t, "https://www.instagram.com/reel/large/").ID
	eventually(t, "the download", func() bool { return k.drop(t, id).HasVideo })
	k.recipeFrom(t, id)
	const video = `{"fileData":{"fileUri":"https://google.example/files/1","mimeType":"video/mp4"},"mediaProcessing":"AUTO"}`
	if asked := k.remote.gemini.askedAbout("recipe of this cooking video"); !strings.Contains(asked, video) || strings.Contains(asked, "inlineData") {
		t.Errorf("Gemini did not get the video: %.300s", asked)
	}
	k.remote.store.expect(t, 1)

	// Without the video, nobody writes a recipe that only looks like it.
	for state, want := range map[string]string{"refused": "does not take this video right now", "FAILED": "cannot read this video"} {
		k.remote.store.become(state)
		call[any](t, k, http.MethodPost, fmt.Sprintf("/api/media/%d/recipe", id), nil)
		eventually(t, "the failure", func() bool { return k.drop(t, id).Recipe == "failed" })
		if got := k.drop(t, id).RecipeError; !strings.Contains(got, want) {
			t.Errorf("%s: error = %q, want %q", state, got, want)
		}
	}
	k.remote.store.expect(t, 2)
	if recipes := call[[]map[string]any](t, k, http.MethodGet, "/api/recipes", nil); len(recipes) != 1 {
		t.Errorf("%d recipes, want only the first", len(recipes))
	}
}

// What the assistant asks about a video again is not uploaded again.
func TestALargeVideoInTheChat(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.operate(does(t, "", "", `look_up {"what":"day"}`), plan(t, "That is a cake.", 0))
	k.remote.telegram.send(partnerB, map[string]any{
		"caption": "What is that?", "video": map[string]any{"file_id": k.remote.addPhoto(make([]byte, 19<<20)), "mime_type": "video/mp4"},
	})
	k.waitForMessage(t, "to 102: That is a cake.")
	if asked := k.seen(); !strings.Contains(asked, "https://google.example/files/1") || strings.Contains(asked, "inlineData") {
		t.Errorf("the assistant did not get the video: %.300s", asked)
	}
	eventually(t, "the end of the answer", func() bool {
		k.remote.store.mu.Lock()
		defer k.remote.store.mu.Unlock()
		return k.remote.store.deleted == 1
	})
	k.remote.store.expect(t, 1)
}

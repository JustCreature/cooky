package gemini_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/gemini"
)

// A model that hangs costs its whole timeout, so the next question goes to the other one first.
func TestAModelThatHangsIsAskedLast(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	closing := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		model, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/v1/models/"), ":")
		mu.Lock()
		asked = append(asked, model)
		mu.Unlock()
		if model == "hangs" {
			<-closing
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"candidates": []any{map[string]any{
			"content": map[string]any{"role": "model", "parts": []any{map[string]any{"text": "Hello"}}},
		}}})
	}))
	defer server.Close()
	defer close(closing)

	client, err := gemini.New(t.Context(), "key", server.URL, []string{"hangs", "answers"}, 200*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if text, err := client.Chat(t.Context(), "Be nice", []domain.ChatMessage{{Role: domain.ChatUser, Text: "Hi"}}); err != nil || text != "Hello" {
			t.Fatalf("answer = %q, %v", text, err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if got := strings.Join(asked, ", "); got != "hangs, answers, answers" {
		t.Errorf("asked %s", got)
	}
}

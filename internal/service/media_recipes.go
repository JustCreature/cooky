package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/gemini"
	"github.com/JustCreature/cooky/internal/repo"
)

// MediaRecipes writes recipes from videos in the background, because Gemini can take minutes to watch one.
type MediaRecipes struct {
	assistant *Assistant
	media     *Media
	repo      *repo.Media
	video     *gemini.Client
	hub       *events.Hub
	wake      chan struct{}

	mu      sync.Mutex
	waiting map[int64][]chan writtenRecipe
}

type writtenRecipe struct {
	recipe domain.Recipe
	err    error
}

// NewMediaRecipes returns a MediaRecipes service. The video client should be patient.
func NewMediaRecipes(assistant *Assistant, media *Media, video *gemini.Client) *MediaRecipes {
	return &MediaRecipes{
		assistant: assistant, media: media, repo: media.repo, video: video, hub: media.hub,
		wake: make(chan struct{}, 1), waiting: map[int64][]chan writtenRecipe{},
	}
}

// Start lets Gemini watch a video and write its recipe. It returns at once: the state of the video says how it went.
// While that is going on, a second request is a conflict.
func (s *MediaRecipes) Start(ctx context.Context, id int64) error {
	drop, err := s.media.Get(ctx, id)
	if err != nil {
		return err
	}
	if drop.Download == domain.DownloadQueued { // a chat message instead of the video would lead to an invented recipe
		return fmt.Errorf("%w: wait until the reel has finished downloading", domain.ErrConflict)
	}
	if _, err := s.attachments(ctx, drop); err != nil {
		return err
	}
	if err := s.repo.QueueRecipe(ctx, id); err != nil {
		return err
	}
	s.hub.Publish(TopicMedia)
	select {
	case s.wake <- struct{}{}:
	default: // already awake
	}
	return nil
}

// Write is like Start, but waits for the recipe.
func (s *MediaRecipes) Write(ctx context.Context, id int64) (domain.Recipe, error) {
	done := make(chan writtenRecipe, 1)
	s.mu.Lock()
	s.waiting[id] = append(s.waiting[id], done)
	s.mu.Unlock()
	// When somebody else has already started it, there is only the waiting left to do.
	if err := s.Start(ctx, id); err != nil && !errors.Is(err, repo.ErrRecipeQueued) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.waiting[id] = slices.DeleteFunc(s.waiting[id], func(other chan writtenRecipe) bool { return other == done })
		return domain.Recipe{}, err
	}
	select {
	case <-ctx.Done():
		return domain.Recipe{}, ctx.Err()
	case result := <-done:
		return result.recipe, result.err
	}
}

// Run writes the queued recipes one after another until ctx ends. What is not finished then continues at the next start.
func (s *MediaRecipes) Run(ctx context.Context) {
	for {
		queued, err := s.repo.QueuedRecipes(ctx)
		if err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "read recipe queue", "err", err)
		}
		for _, id := range queued {
			s.write(ctx, id)
		}
		if len(queued) > 0 && ctx.Err() == nil {
			continue // more may have arrived meanwhile
		}
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		}
	}
}

func (s *MediaRecipes) write(ctx context.Context, id int64) {
	var recipe domain.Recipe
	drop, err := s.media.Get(ctx, id)
	if err == nil {
		recipe, err = s.watch(ctx, drop)
	}
	if err != nil && ctx.Err() != nil {
		return // shutting down: it stays in the queue
	}
	drop.Recipe, drop.RecipeError = domain.RecipeNone, ""
	if err != nil {
		slog.WarnContext(ctx, "recipe from a video failed", "id", id, "err", err)
		drop.Recipe, drop.RecipeError = domain.RecipeFailed, "Something went wrong, please try again."
		if errors.Is(err, domain.ErrUnavailable) || errors.Is(err, domain.ErrInvalid) {
			drop.RecipeError = err.Error()
		}
	} else {
		drop.RecipeID = &recipe.ID
	}
	drop.ID = id
	if err := s.repo.FinishRecipe(context.WithoutCancel(ctx), drop); err != nil && !errors.Is(err, domain.ErrNotFound) { // not found: deleted meanwhile
		slog.ErrorContext(ctx, "save the state of a recipe", "err", err)
		select { // it is still queued, so do not try again at full speed
		case <-ctx.Done():
		case <-time.After(alertRetry):
		}
	}
	s.hub.Publish(TopicMedia)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, done := range s.waiting[id] {
		done <- writtenRecipe{recipe, err}
	}
	delete(s.waiting, id)
}

func (s *MediaRecipes) watch(ctx context.Context, drop domain.MediaDrop) (domain.Recipe, error) {
	video, err := s.attachments(ctx, drop)
	if err != nil {
		return domain.Recipe{}, err
	}
	request := "Write down the recipe of this cooking video as it is shown. Fill in amounts that are not mentioned with sensible ones." +
		"\nTitle: " + drop.Title + "\nCaption: " + drop.Caption
	return s.assistant.write(ctx, s.video, request, domain.RecipeDraft{SourceType: drop.Platform, SourceURL: drop.URL}, video...)
}

// attachments returns what Gemini can look at. It fails when there is nothing to read a recipe from.
func (s *MediaRecipes) attachments(ctx context.Context, drop domain.MediaDrop) ([]gemini.Attachment, error) {
	var video []gemini.Attachment
	switch {
	case drop.Platform == domain.PlatformYouTube:
		return []gemini.Attachment{{URL: drop.URL}}, nil
	case drop.HasVideo:
		path, err := s.media.VideoPath(ctx, drop.ID)
		if err != nil {
			return nil, err
		}
		data, err := os.ReadFile(path) //nolint:gosec // our own media directory
		if err != nil {
			return nil, fmt.Errorf("read video: %w", err)
		}
		if len(data) <= gemini.MaxAttachment {
			video = append(video, gemini.Attachment{MIME: "video/mp4", Data: data})
		}
	}
	if len(video) == 0 && drop.Thumbnail != "" {
		if picture, err := s.media.Picture(drop); err == nil {
			video = append(video, gemini.Attachment{MIME: picture.ContentType, Data: picture.Data})
		}
	}
	if len(video) == 0 && drop.Caption == "" {
		return nil, fmt.Errorf("%w: there is no video or caption yet to read the recipe from", domain.ErrInvalid)
	}
	return video, nil
}

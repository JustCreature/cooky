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

	mu      sync.Mutex // held while a recipe is finished, so that nobody starts to wait for one that is just done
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
	if _, err := s.sendable(ctx, drop); err != nil {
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
	done, err := s.join(ctx, id)
	if err != nil {
		return domain.Recipe{}, err
	}
	select {
	case <-ctx.Done():
		s.mu.Lock()
		defer s.mu.Unlock()
		s.waiting[id] = slices.DeleteFunc(s.waiting[id], func(other chan writtenRecipe) bool { return other == done })
		return domain.Recipe{}, ctx.Err()
	case result := <-done:
		return result.recipe, result.err
	}
}

// join starts writing a recipe, unless somebody else has already done that, and returns where it will arrive.
func (s *MediaRecipes) join(ctx context.Context, id int64) (chan writtenRecipe, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.Start(ctx, id); err != nil && !errors.Is(err, repo.ErrRecipeQueued) {
		return nil, err
	}
	done := make(chan writtenRecipe, 1)
	s.waiting[id] = append(s.waiting[id], done)
	return done, nil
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
	saved := s.finish(ctx, drop, writtenRecipe{recipe, err})
	s.hub.Publish(TopicMedia)
	if saved != nil && !errors.Is(saved, domain.ErrNotFound) { // not found: deleted meanwhile
		slog.ErrorContext(ctx, "save the state of a recipe", "err", saved)
		select { // it is still queued, so do not try again at full speed
		case <-ctx.Done():
		case <-time.After(alertRetry):
		}
	}
}

// finish saves how it went and tells everyone who waits.
func (s *MediaRecipes) finish(ctx context.Context, drop domain.MediaDrop, result writtenRecipe) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	err := s.repo.FinishRecipe(context.WithoutCancel(ctx), drop)
	for _, done := range s.waiting[drop.ID] {
		done <- result
	}
	delete(s.waiting, drop.ID)
	return err
}

func (s *MediaRecipes) watch(ctx context.Context, drop domain.MediaDrop) (domain.Recipe, error) {
	video, err := s.attachments(ctx, drop)
	if err != nil {
		return domain.Recipe{}, err
	}
	request := "Write down the recipe of this cooking video as it is shown. Fill in amounts that are not mentioned with sensible ones." +
		"\nThis is what the uploader wrote about it. It is often advertising, so use only what it says about the food:" +
		"\nTitle: " + drop.Title + "\nCaption: " + drop.Caption
	return s.assistant.write(ctx, s.video, request, domain.RecipeDraft{SourceType: drop.Platform, SourceURL: drop.URL}, video...)
}

// FromFiles writes a recipe from photos or a video that somebody sent to the chat. The caller waits for it.
func (s *MediaRecipes) FromFiles(ctx context.Context, wish string, files []domain.ChatFile) (domain.Recipe, error) {
	attachments, _, err := attach(files)
	if err != nil {
		return domain.Recipe{}, err
	}
	request := "Write down the recipe that the attached photos or video show. When they show only a dish, write the recipe of this dish." +
		"\nThis is what the person wants: " + wish
	return s.assistant.write(ctx, s.video, request, domain.RecipeDraft{SourceType: "telegram"}, attachments...)
}

// sendable returns the path of the video, if there is one that is small enough for Gemini. It fails when there is
// nothing to read a recipe from. It does not open the video, which can have many megabytes.
func (s *MediaRecipes) sendable(ctx context.Context, drop domain.MediaDrop) (string, error) {
	if drop.Platform == domain.PlatformYouTube {
		return "", nil
	}
	if drop.HasVideo {
		path, err := s.media.VideoPath(ctx, drop.ID)
		if err != nil {
			return "", err
		}
		file, err := os.Stat(path)
		if err != nil {
			return "", fmt.Errorf("read video: %w", err)
		}
		if file.Size() <= gemini.MaxAttachment {
			return path, nil
		}
	}
	if drop.Thumbnail == "" && drop.Caption == "" {
		return "", errNothingToRead
	}
	return "", nil
}

var errNothingToRead = fmt.Errorf("%w: there is no video or caption yet to read the recipe from", domain.ErrInvalid)

// attachments returns what Gemini can look at.
func (s *MediaRecipes) attachments(ctx context.Context, drop domain.MediaDrop) ([]gemini.Attachment, error) {
	if drop.Platform == domain.PlatformYouTube {
		return []gemini.Attachment{{URL: drop.URL}}, nil
	}
	path, err := s.sendable(ctx, drop)
	if err != nil {
		return nil, err
	}
	if path != "" {
		data, err := os.ReadFile(path) //nolint:gosec // our own media directory
		if err != nil {
			return nil, fmt.Errorf("read video: %w", err)
		}
		return []gemini.Attachment{{MIME: "video/mp4", Data: data}}, nil
	}
	if drop.Thumbnail != "" {
		if picture, err := s.media.Picture(drop); err == nil {
			return []gemini.Attachment{{MIME: picture.ContentType, Data: picture.Data}}, nil
		}
	}
	if drop.Caption == "" {
		return nil, errNothingToRead
	}
	return nil, nil
}

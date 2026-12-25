package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/repo"
	"github.com/JustCreature/cooky/internal/youtube"
	"github.com/JustCreature/cooky/internal/ytdlp"
)

// TopicMedia is published when videos arrive, finish downloading or are deleted.
const TopicMedia = "media"

var (
	linkPattern = regexp.MustCompile(`https?://[^\s<>()\[\]{}"'“”„«»‘’]+`) // brackets and quotes surround a link in a sentence
	reelPath    = regexp.MustCompile(`^/(?:[A-Za-z0-9._]+/)?(reel|reels|p|tv)/([A-Za-z0-9_-]+)/?$`)
)

// Media manages the videos that people send to the kitchen.
type Media struct {
	repo    *repo.Media
	youtube *youtube.Client
	ytdlp   *ytdlp.Client
	uploads *Uploads
	dir     string
	hub     *events.Hub
	wake    chan struct{}
}

// NewMedia returns a Media service that stores videos in dir.
func NewMedia(r *repo.Media, yt *youtube.Client, dl *ytdlp.Client, uploads *Uploads, dir string, hub *events.Hub) *Media {
	return &Media{repo: r, youtube: yt, ytdlp: dl, uploads: uploads, dir: dir, hub: hub, wake: make(chan struct{}, 1)}
}

// List returns all videos, newest first.
func (s *Media) List(ctx context.Context) ([]domain.MediaDrop, error) {
	drops, err := s.repo.List(ctx)
	for i := range drops {
		drops[i] = complete(drops[i])
	}
	return drops, err
}

// Get returns one video.
func (s *Media) Get(ctx context.Context, id int64) (domain.MediaDrop, error) {
	drop, err := s.repo.Get(ctx, id)
	return complete(drop), err
}

func complete(d domain.MediaDrop) domain.MediaDrop {
	d.HasVideo = d.Video != ""
	if d.Platform == domain.PlatformYouTube {
		d.VideoID = youtube.VideoID(d.URL)
	}
	return d
}

// FindLink returns the first YouTube or Instagram link of a message in its standard form, and the rest of the text.
func FindLink(text string) (link, rest string) {
	for _, at := range linkPattern.FindAllStringIndex(text, -1) {
		candidate := strings.TrimRight(text[at[0]:at[1]], ".,;:!?…") // the end of the sentence
		if _, clean := recognise(candidate); clean != "" {
			rest = strings.TrimSpace(text[:at[0]] + text[at[0]+len(candidate):])
			if !strings.ContainsFunc(rest, isWordRune) {
				rest = "" // "()" or "." is no caption
			}
			return clean, rest
		}
	}
	return "", text
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// recognise returns the platform and the standard form of a link. Both are empty for other websites.
func recognise(link string) (platform, clean string) {
	if id := youtube.VideoID(link); id != "" {
		return domain.PlatformYouTube, youtube.WatchURL(id)
	}
	u, err := url.Parse(link)
	if err != nil || strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") != "instagram.com" {
		return "", ""
	}
	m := reelPath.FindStringSubmatch(u.Path)
	if m == nil {
		return "", ""
	}
	kind := m[1]
	if kind == "reels" {
		kind = "reel"
	}
	return domain.PlatformInstagram, "https://www.instagram.com/" + kind + "/" + m[2] + "/"
}

// AddLink saves a YouTube video or an Instagram reel. A link that is already there is not added twice.
func (s *Media) AddLink(ctx context.Context, link, caption, sender string) (domain.MediaDrop, error) {
	platform, clean := recognise(link)
	if platform == "" {
		return domain.MediaDrop{}, fmt.Errorf("%w: this is not a link to a YouTube video or an Instagram reel", domain.ErrInvalid)
	}
	if known, err := s.repo.ByURL(ctx, clean); err == nil || !errors.Is(err, domain.ErrNotFound) {
		return complete(known), err
	}
	drop := domain.MediaDrop{Platform: platform, URL: clean, Caption: caption, Sender: sender, Download: domain.DownloadNone}
	if platform == domain.PlatformYouTube {
		s.describe(ctx, &drop)
	} else {
		drop.Title, drop.Download = "Instagram reel", domain.DownloadQueued
	}
	added, err := s.create(ctx, drop)
	if errors.Is(err, domain.ErrConflict) { // someone else sent the same link while YouTube was asked for the title
		known, err := s.repo.ByURL(ctx, clean)
		return complete(known), err
	}
	return added, err
}

// describe adds the title and preview picture. The video works without them.
func (s *Media) describe(ctx context.Context, drop *domain.MediaDrop) {
	id := youtube.VideoID(drop.URL)
	title, err := s.youtube.Title(ctx, id)
	if err != nil {
		slog.WarnContext(ctx, "video title failed", "err", err)
	}
	if drop.Title = title; title == "" {
		drop.Title = "YouTube video"
	}
	picture, err := s.youtube.Thumbnail(ctx, id)
	if err == nil {
		drop.Thumbnail, err = s.uploads.Save(picture)
	}
	if err != nil {
		slog.WarnContext(ctx, "video thumbnail failed", "err", err)
	}
}

// AddFile saves a video, or a screenshot of one, that was sent directly. Either can be nil.
func (s *Media) AddFile(ctx context.Context, video io.Reader, picture []byte, caption, sender string) (domain.MediaDrop, error) {
	drop := domain.MediaDrop{Platform: domain.PlatformInstagram, Title: headline(caption), Caption: caption, Sender: sender, Download: domain.DownloadNone}
	var err error
	if video != nil {
		if drop.Video, err = s.store(video); err != nil {
			return drop, err
		}
	}
	if len(picture) > 0 {
		if drop.Thumbnail, err = s.uploads.Save(picture); err != nil {
			s.removeFiles(ctx, drop)
			return drop, err
		}
	}
	return s.create(ctx, drop)
}

// create saves a drop. When that fails, its files are deleted, because nothing refers to them.
func (s *Media) create(ctx context.Context, drop domain.MediaDrop) (domain.MediaDrop, error) {
	id, err := s.repo.Create(ctx, drop)
	if err != nil {
		s.removeFiles(ctx, drop)
		return drop, err
	}
	s.hub.Publish(TopicMedia)
	if drop.Download == domain.DownloadQueued {
		s.startDownloads()
	}
	return s.Get(ctx, id)
}

func (s *Media) store(video io.Reader) (string, error) {
	if err := os.MkdirAll(s.dir, 0o750); err != nil {
		return "", fmt.Errorf("create media directory: %w", err)
	}
	name := rand.Text() + ".mp4"
	file, err := os.OpenFile(filepath.Join(s.dir, name), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600) //nolint:gosec // random name
	if err != nil {
		return "", fmt.Errorf("save video: %w", err)
	}
	_, err = io.Copy(file, video)
	if err = errors.Join(err, file.Close()); err != nil {
		_ = os.Remove(file.Name())
		return "", fmt.Errorf("save video: %w", err)
	}
	return name, nil
}

// VideoPath returns where the video of a drop is stored.
func (s *Media) VideoPath(ctx context.Context, id int64) (string, error) {
	drop, err := s.repo.Get(ctx, id)
	if err != nil {
		return "", err
	}
	if drop.Video == "" {
		return "", domain.ErrNotFound
	}
	return filepath.Join(s.dir, drop.Video), nil
}

// Picture returns the preview picture of a drop.
func (s *Media) Picture(drop domain.MediaDrop) (domain.Image, error) {
	return s.uploads.Open(drop.Thumbnail)
}

// Delete removes a video with its files.
func (s *Media) Delete(ctx context.Context, id int64) error {
	drop, err := s.repo.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	s.removeFiles(ctx, drop)
	s.hub.Publish(TopicMedia)
	return nil
}

func (s *Media) removeFiles(ctx context.Context, drop domain.MediaDrop) {
	s.uploads.Remove(ctx, drop.Thumbnail)
	if drop.Video == "" {
		return
	}
	if err := os.Remove(filepath.Join(s.dir, drop.Video)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		slog.WarnContext(ctx, "remove video", "err", err)
	}
}

// Retry downloads a reel again after a failure.
func (s *Media) Retry(ctx context.Context, id int64) error {
	drop, err := s.repo.Get(ctx, id)
	if err != nil {
		return err
	}
	if drop.Download != domain.DownloadFailed {
		return fmt.Errorf("%w: there is nothing to retry", domain.ErrConflict)
	}
	drop.Download = domain.DownloadQueued
	if err := s.repo.Update(ctx, drop); err != nil {
		return err
	}
	s.hub.Publish(TopicMedia)
	s.startDownloads()
	return nil
}

func (s *Media) startDownloads() {
	select {
	case s.wake <- struct{}{}:
	default: // already awake
	}
}

// Run downloads queued reels one after another until ctx ends.
func (s *Media) Run(ctx context.Context) {
	for {
		queued, err := s.repo.Queued(ctx)
		if err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "read download queue", "err", err)
		}
		for _, drop := range queued {
			s.download(ctx, drop)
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

func (s *Media) download(ctx context.Context, drop domain.MediaDrop) {
	err := s.fetch(ctx, &drop)
	if err != nil && ctx.Err() != nil {
		return // shutting down: it stays in the queue
	}
	drop.Download = domain.DownloadNone
	if err != nil {
		slog.WarnContext(ctx, "reel download failed", "err", err)
		drop.Download = domain.DownloadFailed
	}
	// A finished download is saved also when the server is stopping, or its files would be left over.
	err = s.repo.Update(context.WithoutCancel(ctx), drop)
	if err != nil {
		s.removeFiles(ctx, drop)
	}
	if err != nil && !errors.Is(err, domain.ErrNotFound) { // not found: deleted meanwhile
		slog.ErrorContext(ctx, "save download", "err", err)
		select { // the reel is still queued, so do not try again at full speed
		case <-ctx.Done():
		case <-time.After(alertRetry):
		}
	}
	s.hub.Publish(TopicMedia)
}

func (s *Media) fetch(ctx context.Context, drop *domain.MediaDrop) error {
	dir, err := os.MkdirTemp("", "cooky-reel-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	video, err := s.ytdlp.Download(ctx, drop.URL, dir)
	if err != nil {
		return err
	}
	file, err := os.Open(video.Path)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	if drop.Video, err = s.store(file); err != nil {
		return err
	}
	if video.Caption != "" {
		drop.Caption = video.Caption
	}
	drop.Title = headline(drop.Caption)
	if video.Thumbnail != "" {
		picture, err := os.ReadFile(video.Thumbnail)
		if err == nil {
			drop.Thumbnail, err = s.uploads.Save(picture)
		}
		if err != nil {
			slog.WarnContext(ctx, "reel thumbnail failed", "err", err)
		}
	}
	return nil
}

// headline is the first line of a caption, shortened.
func headline(caption string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(caption), "\n")
	if first == "" {
		return "Instagram reel"
	}
	if runes := []rune(first); len(runes) > 80 {
		return string(runes[:79]) + "…"
	}
	return first
}

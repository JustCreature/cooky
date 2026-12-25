// Package ytdlp downloads videos with the yt-dlp command line tool.
package ytdlp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

const (
	timeout = 3 * time.Minute
	maxSize = "100M"
)

// Video is a finished download. The files live in the directory that was passed to Download.
type Video struct {
	Path      string
	Thumbnail string // may be empty
	Title     string
	Caption   string
}

// Client runs yt-dlp.
type Client struct {
	Command string
}

// Download saves the video behind a link into dir. The link must have been validated by the caller.
func (c *Client) Download(ctx context.Context, link, dir string) (Video, error) {
	if _, err := exec.LookPath(c.Command); err != nil {
		return Video{}, fmt.Errorf("%w: yt-dlp is not installed", domain.ErrUnavailable)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	//nolint:gosec // the command comes from our configuration, and "--" keeps the link from being read as an option
	cmd := exec.CommandContext(ctx, c.Command, "--no-config", "--no-playlist", "--no-progress", "--max-filesize", maxSize,
		"--format", "best[ext=mp4]/mp4", "--write-thumbnail", "--write-info-json",
		"--output", filepath.Join(dir, "video.%(ext)s"), "--", link)
	var problems bytes.Buffer
	cmd.Stderr = &problems
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		lines := strings.Split(strings.TrimSpace(problems.String()), "\n")
		return Video{}, fmt.Errorf("yt-dlp: %w: %s", err, lines[len(lines)-1])
	}
	return read(dir)
}

func read(dir string) (Video, error) {
	video := Video{Path: filepath.Join(dir, "video.mp4")}
	if _, err := os.Stat(video.Path); err != nil {
		return Video{}, errors.New("yt-dlp: no MP4 video was saved, it may be too large")
	}
	for _, ext := range []string{".jpg", ".webp", ".png"} {
		if path := filepath.Join(dir, "video"+ext); fileExists(path) {
			video.Thumbnail = path
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "video.info.json")) //nolint:gosec // our own directory
	if err != nil {
		return video, nil // title and caption are nice to have
	}
	var info struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	if json.Unmarshal(data, &info) == nil {
		video.Title, video.Caption = info.Title, info.Description
	}
	return video, nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

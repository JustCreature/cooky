package gemini

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"time"

	"google.golang.org/genai"

	"github.com/JustCreature/cooky/internal/domain"
)

const (
	uploadTime = 5 * time.Minute // for the upload, and until Google has looked through the file
	forgetTime = 20 * time.Second
	lookAgain  = 500 * time.Millisecond
)

// Hold makes attachments fit into a question. What is too large goes to Google first, and stays there until forget is called: a video of 19 MB was once left
// out, and its recipe came from the caption. Google deletes such files after two days in any case. Whoever asks only once does not need this, because Converse
// does it, too.
func (c *Client) Hold(ctx context.Context, attachments []Attachment) (held []Attachment, forget func(), err error) {
	held = slices.Clone(attachments)
	var names []string
	forget = func() {
		for _, name := range names {
			c.forget(ctx, name)
		}
	}
	sizes, sum := make([]int64, len(held)), int64(0)
	for i, a := range held {
		if sizes[i], err = a.size(); err != nil {
			return nil, nil, err
		}
		sum += sizes[i]
	}
	for sum > MaxAttachment {
		largest := slices.Index(sizes, slices.Max(sizes))
		file, err := c.upload(ctx, held[largest], sizes[largest])
		if file != nil {
			names = append(names, file.Name)
		}
		if err != nil {
			forget()
			return nil, nil, err
		}
		held[largest] = Attachment{MIME: held[largest].MIME, URL: file.URI}
		sum, sizes[largest] = sum-sizes[largest], 0
	}
	for i, a := range held {
		if a.Path == "" || a.URL != "" {
			continue
		}
		if held[i].Data, err = os.ReadFile(a.Path); err != nil {
			forget()
			return nil, nil, fmt.Errorf("read attachment: %w", err)
		}
	}
	return held, forget, nil
}

// upload returns the file also with an error when Google has a part of it, so that it can be deleted.
func (c *Client) upload(ctx context.Context, a Attachment, size int64) (*genai.File, error) {
	unavailable := func(err error) error {
		slog.WarnContext(ctx, "gemini did not take a file", "bytes", size, "err", err)
		return fmt.Errorf("%w: Gemini does not take this video right now, please try again in a minute", domain.ErrUnavailable)
	}
	if c.shared.api == nil {
		return nil, fmt.Errorf("%w: GEMINI_API_KEY is not set", domain.ErrUnavailable)
	}
	var content io.Reader = bytes.NewReader(a.Data)
	if a.Path != "" {
		video, err := os.Open(a.Path) // it can be larger than the memory of a small computer allows
		if err != nil {
			return nil, fmt.Errorf("read attachment: %w", err)
		}
		defer func() { _ = video.Close() }()
		content = video
	}
	ctx, cancel := context.WithTimeout(ctx, uploadTime)
	defer cancel()
	start := time.Now()
	file, err := c.shared.api.Files.Upload(ctx, content, &genai.UploadFileConfig{MIMEType: a.MIME})
	if err != nil {
		return nil, unavailable(err)
	}
	for file.State == genai.FileStateProcessing {
		select {
		case <-time.After(lookAgain):
		case <-ctx.Done():
			return file, unavailable(ctx.Err())
		}
		now, err := c.shared.api.Files.Get(ctx, file.Name, nil)
		if err != nil {
			return file, unavailable(err)
		}
		file = now
	}
	if file.State == genai.FileStateFailed {
		return file, fmt.Errorf("%w: Gemini cannot read this video", domain.ErrInvalid)
	}
	slog.InfoContext(ctx, "gemini has a file", "bytes", size, "ms", time.Since(start).Milliseconds())
	return file, nil
}

func (c *Client) forget(ctx context.Context, name string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), forgetTime)
	defer cancel()
	if _, err := c.shared.api.Files.Delete(ctx, name, nil); err != nil {
		slog.WarnContext(ctx, "gemini keeps a file for two days", "err", err)
	}
}

// size is how many bytes of an attachment are in the question itself.
func (a Attachment) size() (int64, error) {
	if a.URL != "" || a.Path == "" {
		return int64(len(a.Data)), nil
	}
	file, err := os.Stat(a.Path)
	if err != nil {
		return 0, fmt.Errorf("read attachment: %w", err)
	}
	return file.Size(), nil
}

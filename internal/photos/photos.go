// Package photos downloads background pictures from Lorem Picsum, which serves
// Unsplash photos without an API key.
package photos

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const maxBytes = 5 << 20

// Client downloads pictures.
type Client struct {
	HTTP    *http.Client
	BaseURL string
}

// Fetch returns the WebP picture that belongs to seed, in the resolution of the kitchen iPad.
func (c *Client) Fetch(ctx context.Context, seed string) ([]byte, error) {
	target := c.BaseURL + "/seed/" + url.PathEscape(seed) + "/2048/1536.webp"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("picsum: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK || !strings.HasPrefix(res.Header.Get("Content-Type"), "image/webp") {
		return nil, fmt.Errorf("picsum: unexpected answer %s (%s)", res.Status, res.Header.Get("Content-Type"))
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("picsum: %w", err)
	}
	if len(data) > maxBytes {
		return nil, fmt.Errorf("picsum: picture is larger than %d bytes", maxBytes)
	}
	return data, nil
}

package spotify

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

const (
	scopes       = "user-read-playback-state user-modify-playback-state"
	loginTime    = 10 * time.Minute
	maxLogins    = 16 // unfinished sign-ins; more are not from people
	expiryMargin = time.Minute
)

// ErrSignedOut means that nobody is signed in, or that the sign-in expired. Spotify ends it after six months.
var ErrSignedOut = fmt.Errorf("%w: connect Spotify first", domain.ErrConflict)

// ErrUnknownAccount means that the owner of the client id has not added this account. Signing in works all the same, but no request.
var ErrUnknownAccount = fmt.Errorf("%w: Spotify does not let this account use Kitchen Hub yet, add it in the Spotify dashboard under User Management", domain.ErrConflict)

// token is stored in a file of its own and not in the database, because the database is copied to cloud backups.
type token struct {
	Access  string    `json:"access_token"`
	Refresh string    `json:"refresh_token"`
	Expires time.Time `json:"expires"`
}

type login struct {
	verifier string
	expires  time.Time
}

// LoginURL starts a sign-in and returns the Spotify page to open. It uses PKCE, so there is no client secret.
func (c *Client) LoginURL() string {
	state, verifier := rand.Text(), rand.Text()+rand.Text()
	c.mu.Lock()
	if c.logins == nil {
		c.logins = map[string]login{}
	}
	for key, l := range c.logins {
		if c.Now().After(l.expires) {
			delete(c.logins, key)
		}
	}
	if len(c.logins) >= maxLogins {
		delete(c.logins, slices.MinFunc(slices.Collect(maps.Keys(c.logins)), func(a, b string) int {
			return c.logins[a].expires.Compare(c.logins[b].expires)
		}))
	}
	c.logins[state] = login{verifier, c.Now().Add(loginTime)}
	c.mu.Unlock()

	sum := sha256.Sum256([]byte(verifier))
	return c.AccountsURL + "/authorize?" + url.Values{
		"client_id": {c.ClientID}, "response_type": {"code"}, "redirect_uri": {c.RedirectURL}, "scope": {scopes}, "state": {state},
		"code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])},
	}.Encode()
}

// FinishLogin exchanges the code that Spotify sent back. Every state works only once. The new account replaces the one before,
// unless undo is called.
func (c *Client) FinishLogin(ctx context.Context, state, code string) (undo func() error, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l, ok := c.logins[state]
	delete(c.logins, state)
	if !ok || c.Now().After(l.expires) {
		return nil, fmt.Errorf("%w: this sign-in is too old, please start again", domain.ErrInvalid)
	}
	if code == "" {
		return nil, fmt.Errorf("%w: Spotify sent no code", domain.ErrInvalid)
	}
	_ = c.load() // nobody may be signed in
	before := c.token
	undo = func() error {
		c.mu.Lock()
		defer c.mu.Unlock()
		if before == nil {
			return c.forget()
		}
		c.token = before
		return c.save()
	}
	return undo, c.exchange(ctx, url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {c.RedirectURL}, "code_verifier": {l.verifier},
	})
}

// CancelLogin forgets a sign-in that the person refused.
func (c *Client) CancelLogin(state string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.logins, state)
}

// SignedIn tells whether there is a stored sign-in.
func (c *Client) SignedIn() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.load() == nil
}

// SignOut forgets the sign-in.
func (c *Client) SignOut() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.forget()
}

// access returns a valid access token. Refreshing happens under the lock, because Spotify may replace the refresh token.
func (c *Client) access(ctx context.Context, rejected string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.load(); err != nil {
		return "", err
	}
	if c.token.Access != rejected && c.Now().Before(c.token.Expires.Add(-expiryMargin)) {
		return c.token.Access, nil
	}
	if err := c.exchange(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {c.token.Refresh}}); err != nil {
		return "", err
	}
	return c.token.Access, nil
}

// exchange must be called with the lock held, like everything below.
func (c *Client) exchange(ctx context.Context, form url.Values) error {
	form.Set("client_id", c.ClientID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.AccountsURL+"/api/token", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("spotify sign-in: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	var answer struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Seconds int    `json:"expires_in"`
		Error   string `json:"error"`
	}
	err = json.NewDecoder(res.Body).Decode(&answer)
	if answer.Error == "invalid_grant" {
		return errors.Join(ErrSignedOut, c.forget())
	}
	if err != nil || res.StatusCode != http.StatusOK || answer.Access == "" {
		return fmt.Errorf("spotify sign-in: %s %s", res.Status, answer.Error)
	}
	next := token{Access: answer.Access, Refresh: answer.Refresh, Expires: c.Now().Add(time.Duration(answer.Seconds) * time.Second)}
	if next.Refresh == "" && c.token != nil {
		next.Refresh = c.token.Refresh
	}
	c.token = &next
	return c.save()
}

func (c *Client) load() error {
	if c.token != nil {
		return nil
	}
	data, err := os.ReadFile(c.File)
	if errors.Is(err, fs.ErrNotExist) {
		return ErrSignedOut
	}
	if err != nil {
		return fmt.Errorf("read spotify sign-in: %w", err)
	}
	var stored token
	if err := json.Unmarshal(data, &stored); err != nil || stored.Refresh == "" {
		return ErrSignedOut
	}
	c.token = &stored
	return nil
}

func (c *Client) save() error {
	data, err := json.Marshal(c.token) //nolint:gosec // it is written to a private file
	if err != nil {
		return err
	}
	// Write and rename, so that a power cut cannot leave half a file.
	if err := os.WriteFile(c.File+".tmp", data, 0o600); err != nil {
		return fmt.Errorf("save spotify sign-in: %w", err)
	}
	return os.Rename(c.File+".tmp", c.File)
}

func (c *Client) forget() error {
	c.token = nil
	if err := os.Remove(c.File); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove spotify sign-in: %w", err)
	}
	return nil
}

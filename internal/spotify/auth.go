package spotify

import (
	"cmp"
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

// account is a person who has signed in.
type account struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Access  string    `json:"access_token"`
	Refresh string    `json:"refresh_token"` // empty when the person has to sign in again
	Expires time.Time `json:"expires"`
}

// signIns are stored in a file of their own and not in the database, because the database is copied to cloud backups.
type signIns struct {
	Active   string    `json:"active"` // the id of the account that plays, if any
	Accounts []account `json:"accounts"`
}

// unnamed is the id of an account that was connected before accounts had names, until Identify finds out whose it is.
const unnamed = "unnamed"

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
		"show_dialog":           {"true"}, // or Spotify silently takes the account that the browser used last
		"code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])},
	}.Encode()
}

// FinishLogin exchanges the code that Spotify sent back, and remembers whose account it is. That account plays from now on. Every
// state works only once.
func (c *Client) FinishLogin(ctx context.Context, state, code string) error {
	c.mu.Lock()
	l, ok := c.logins[state]
	delete(c.logins, state)
	c.mu.Unlock()
	if !ok || c.Now().After(l.expires) {
		return fmt.Errorf("%w: this sign-in is too old, please start again", domain.ErrInvalid)
	}
	if code == "" {
		return fmt.Errorf("%w: Spotify sent no code", domain.ErrInvalid)
	}
	fresh, err := c.exchange(ctx, url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {c.RedirectURL}, "code_verifier": {l.verifier},
	})
	if err != nil {
		return err
	}
	// Signing in works with every account. This first request shows whether Spotify lets it use the app.
	if fresh.ID, fresh.Name, err = c.owner(ctx, fresh.Access); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.load(); err != nil {
		return err
	}
	if known := c.find(fresh.ID); known != nil {
		*known = fresh
	} else {
		c.stored.Accounts = append(c.stored.Accounts, fresh)
	}
	c.stored.Active = fresh.ID
	return c.save()
}

const anyName = "Spotify account"

// owner asks whose access token this is.
func (c *Client) owner(ctx context.Context, access string) (id, name string, err error) {
	var profile struct {
		AccountID string `json:"account_id"` // never changes, other than the id
		ID        string `json:"id"`
		Name      string `json:"display_name"` // may be null
	}
	if _, err := c.request(ctx, access, http.MethodGet, "/v1/me", nil, &profile); err != nil {
		return "", "", err
	}
	if id = cmp.Or(profile.AccountID, profile.ID); id == "" {
		return "", "", fmt.Errorf("%w: Spotify did not say whose account this is", domain.ErrUnavailable)
	}
	return id, cmp.Or(strings.TrimSpace(profile.Name), anyName), nil
}

// Identify finds out whose sign-in it is that an older version has stored without a name.
func (c *Client) Identify(ctx context.Context) error {
	c.mu.Lock()
	err := c.load()
	needed := err == nil && c.stored.Active == unnamed
	c.mu.Unlock()
	if !needed {
		return err
	}
	access, err := c.access(ctx, "")
	if err != nil {
		return err
	}
	id, name, err := c.owner(ctx, access)
	if err != nil {
		return err
	}
	return c.change(unnamed, func(a *account) error {
		if c.stored.Active == unnamed {
			c.stored.Active = id
		}
		if c.find(id) == nil {
			a.ID, a.Name = id, name
			return nil
		}
		c.stored.Accounts = slices.DeleteFunc(c.stored.Accounts, func(a account) bool { return a.ID == unnamed }) // signed in again meanwhile
		return nil
	})
}

// CancelLogin forgets a sign-in that the person refused.
func (c *Client) CancelLogin(state string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.logins, state)
}

// Accounts lists everyone who has signed in, in the order of their first time.
func (c *Client) Accounts() []domain.MusicAccount {
	c.mu.Lock()
	defer c.mu.Unlock()
	list := []domain.MusicAccount{}
	if c.load() != nil {
		return list
	}
	for _, a := range c.stored.Accounts {
		list = append(list, domain.MusicAccount{ID: a.ID, Name: a.Name, Active: a.ID == c.stored.Active, Expired: a.Refresh == ""})
	}
	return list
}

// Use lets another account play that has signed in before.
func (c *Client) Use(id string) error {
	return c.change(id, func(a *account) error {
		if a.Refresh == "" {
			return ErrSignedOut
		}
		c.stored.Active = id
		return nil
	})
}

// Forget removes an account.
func (c *Client) Forget(id string) error {
	return c.change(id, func(*account) error {
		c.stored.Accounts = slices.DeleteFunc(c.stored.Accounts, func(a account) bool { return a.ID == id })
		if c.stored.Active == id {
			c.stored.Active = ""
		}
		return nil
	})
}

func (c *Client) change(id string, change func(*account) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.load(); err != nil {
		return err
	}
	a := c.find(id)
	if a == nil {
		return domain.ErrNotFound
	}
	if err := change(a); err != nil {
		return err
	}
	return c.save()
}

// access returns a valid access token of the active account. Refreshing happens under the lock, because Spotify may replace the
// refresh token.
func (c *Client) access(ctx context.Context, rejected string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.load(); err != nil {
		return "", err
	}
	a := c.find(c.stored.Active)
	if a == nil {
		return "", ErrSignedOut
	}
	if a.Access != rejected && c.Now().Before(a.Expires.Add(-expiryMargin)) {
		return a.Access, nil
	}
	fresh, err := c.exchange(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {a.Refresh}})
	if errors.Is(err, ErrSignedOut) { // the account stays in the list, so that signing in again is one tap
		a.Access, a.Refresh, c.stored.Active = "", "", ""
		return "", errors.Join(err, c.save())
	}
	if err != nil {
		return "", err
	}
	a.Access, a.Refresh, a.Expires = fresh.Access, cmp.Or(fresh.Refresh, a.Refresh), fresh.Expires
	return a.Access, c.save()
}

// exchange gets new tokens. They do not say whose they are.
func (c *Client) exchange(ctx context.Context, form url.Values) (account, error) {
	form.Set("client_id", c.ClientID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.AccountsURL+"/api/token", strings.NewReader(form.Encode()))
	if err != nil {
		return account{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return account{}, fmt.Errorf("spotify sign-in: %w", err)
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
		return account{}, ErrSignedOut
	}
	if err != nil || res.StatusCode != http.StatusOK || answer.Access == "" {
		return account{}, fmt.Errorf("spotify sign-in: %s %s", res.Status, answer.Error)
	}
	return account{Access: answer.Access, Refresh: answer.Refresh, Expires: c.Now().Add(time.Duration(answer.Seconds) * time.Second)}, nil
}

// find must be called with the lock held and after load, like everything below.
func (c *Client) find(id string) *account {
	at := slices.IndexFunc(c.stored.Accounts, func(a account) bool { return a.ID == id })
	if at < 0 {
		return nil
	}
	return &c.stored.Accounts[at]
}

func (c *Client) load() error {
	if c.stored != nil {
		return nil
	}
	data, err := os.ReadFile(c.File)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read spotify sign-ins: %w", err)
	}
	c.stored = &signIns{}
	if err == nil && json.Unmarshal(data, c.stored) != nil {
		c.stored = &signIns{} // people can sign in again
	}
	var older account // before a household could have several, the file had only the tokens of one
	if err == nil && len(c.stored.Accounts) == 0 && json.Unmarshal(data, &older) == nil && older.Refresh != "" {
		older.ID, older.Name = unnamed, anyName
		c.stored = &signIns{Active: unnamed, Accounts: []account{older}}
	}
	return nil
}

func (c *Client) save() error {
	if len(c.stored.Accounts) == 0 {
		if err := os.Remove(c.File); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove spotify sign-ins: %w", err)
		}
		return nil
	}
	data, err := json.Marshal(c.stored) //nolint:gosec // it is written to a private file
	if err != nil {
		return err
	}
	// Write and rename, so that a power cut cannot leave half a file.
	if err := os.WriteFile(c.File+".tmp", data, 0o600); err != nil {
		return fmt.Errorf("save spotify sign-ins: %w", err)
	}
	return os.Rename(c.File+".tmp", c.File)
}

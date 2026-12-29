package app_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/domain"
)

// spotifyFake plays both the sign-in server and the player of Spotify. The code "good" belongs to Alex, "sam" to Sam.
type spotifyFake struct {
	mu        sync.Mutex
	challenge string         // from the sign-in page
	tokens    int            // number of tokens given out
	newest    map[string]int // of each person; only this pair is valid
	stranger  string         // this person is not registered in the dashboard
	expired   bool           // the sign-in is older than six months
	limited   bool
	idle      bool // no speaker is active
	playing   bool
	speaker   string
	volume    int
	track     int
	requests  int
	wait      func() // before a request to the player is answered
}

func (f *spotifyFake) set(change func(*spotifyFake)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

func (f *spotifyFake) signIn(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	person := ""
	switch r.FormValue("grant_type") {
	case "authorization_code":
		sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(sum[:]) == f.challenge {
			person = map[string]string{"good": "Alex", "sam": "Sam"}[r.FormValue("code")]
		}
	case "refresh_token":
		if !f.expired {
			person = f.owner("refresh", r.FormValue("refresh_token"))
		}
	}
	if person == "" || r.FormValue("client_id") != "client" {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
		return
	}
	f.tokens++
	if f.newest == nil {
		f.newest = map[string]int{}
	}
	f.newest[person] = f.tokens
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token": fmt.Sprintf("access-%s-%d", person, f.tokens), "refresh_token": fmt.Sprintf("refresh-%s-%d", person, f.tokens), "expires_in": 3600,
	})
}

// owner says whose token this is. It is empty when the token is not valid.
func (f *spotifyFake) owner(kind, token string) string {
	for person, n := range f.newest {
		if token == fmt.Sprintf("%s-%s-%d", kind, person, n) {
			return person
		}
	}
	return ""
}

func (f *spotifyFake) player(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	wait := f.wait
	f.mu.Unlock()
	if wait != nil {
		wait()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	person := f.owner("access", strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if person == "" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	f.requests++
	if f.stranger == person { // the documentation has another text than the server
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("The user is not registered for this application. Please check your settings on https://developer.spotify.com/dashboard."))
		return
	}
	if r.URL.Path == "/v1/me" {
		_ = json.NewEncoder(w).Encode(map[string]any{"account_id": "id-" + person, "id": "old-" + person, "display_name": person})
		return
	}
	if f.limited {
		w.Header().Set("Retry-After", "20")
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	device := func(id string) map[string]any {
		return map[string]any{"id": id, "name": "Kitchen " + id, "type": "TV", "is_active": id == f.speaker, "volume_percent": f.volume, "supports_volume": true}
	}
	command := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/v1/me/player")
	if f.idle && command != "GET " && command != "GET /devices" && command != "PUT " {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"status":404,"message":"No active device","reason":"NO_ACTIVE_DEVICE"}}`))
		return
	}
	switch command {
	case "GET ":
		if f.idle {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"is_playing": f.playing, "progress_ms": 1000, "device": device(f.speaker),
			"item": map[string]any{
				"name": strings.TrimSuffix(fmt.Sprintf("Track %d of %s", f.track, person), " of Alex"), "duration_ms": 200_000,
				"artists": []any{map[string]any{"name": "Nina"}, map[string]any{"name": "Simone"}},
				"album":   map[string]any{"images": []any{artwork(640), artwork(300), artwork(64)}},
			},
		})
		return
	case "GET /devices":
		_ = json.NewEncoder(w).Encode(map[string]any{"devices": []any{device("tv"), device("ipad"), map[string]any{"id": nil, "name": "Hidden"}}})
		return
	case "PUT /play":
		f.playing = true
	case "PUT /pause":
		f.playing = false
	case "POST /next":
		f.track++
	case "POST /previous":
		f.track--
	case "PUT /volume":
		_, _ = fmt.Sscan(r.URL.Query().Get("volume_percent"), &f.volume)
	case "PUT ":
		var in struct {
			IDs []string `json:"device_ids"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		f.speaker, f.idle, f.playing = in.IDs[0], false, true
	}
	w.WriteHeader(http.StatusNoContent)
}

func artwork(width int) map[string]any {
	return map[string]any{"url": fmt.Sprintf("https://i.example/%d.jpg", width), "width": width}
}

func (k kitchen) music(t *testing.T) domain.Music {
	t.Helper()
	return call[domain.Music](t, k, http.MethodGet, "/api/music", nil)
}

// location requests a page and returns the address it redirects to.
func (k kitchen) location(t *testing.T, path string) (int, *url.URL) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, k.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultTransport.RoundTrip(req) // does not follow redirects
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	to, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, to
}

// connectMusic signs in like a person with a browser, with one screen open.
func (k kitchen) connectMusic(t *testing.T) (state string) {
	t.Helper()
	_, stop := k.hub.Subscribe()
	t.Cleanup(stop)
	_, page := k.location(t, "/api/music/login")
	query := page.Query()
	if page.Path != "/authorize" || query.Get("redirect_uri") != "https://kitchen.example/api/music/callback" || query.Get("code_challenge_method") != "S256" || query.Get("show_dialog") != "true" {
		t.Fatalf("sign-in page = %s", page)
	}
	k.remote.spotify.set(func(f *spotifyFake) {
		f.challenge, f.speaker, f.track, f.volume = query.Get("code_challenge"), "tv", 1, 40
	})
	state = query.Get("state")
	if code, to := k.location(t, "/api/music/callback?code=good&state="+state); code != http.StatusFound || to.Path != "/" {
		t.Fatalf("callback = %d %s", code, to)
	}
	return state
}

func TestSpotifySignInAndControls(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	if m := k.music(t); !m.Configured || m.Connected {
		t.Errorf("before the sign-in = %+v", m)
	}
	state := k.connectMusic(t)
	eventually(t, "the current track", func() bool { return k.music(t).Title == "Track 1" })
	m := k.music(t)
	if m.Artist != "Nina, Simone" || m.Artwork != "https://i.example/300.jpg" || m.Speaker.Name != "Kitchen tv" || m.Speaker.Volume != 40 || m.Playing {
		t.Errorf("music = %+v", m)
	}
	if code, to := k.location(t, "/api/music/callback?code=good&state="+state); code != http.StatusFound || to.String() != "/?music=failed" {
		t.Errorf("using a sign-in twice = %d %s", code, to)
	}

	call[any](t, k, http.MethodPost, "/api/music/control/play", nil)
	if !k.music(t).Playing {
		t.Error("the screen should show the change at once")
	}
	call[any](t, k, http.MethodPost, "/api/music/control/next", nil)
	call[any](t, k, http.MethodPut, "/api/music/volume", map[string]any{"percent": 65})
	eventually(t, "the next track", func() bool { return k.music(t).Title == "Track 2" && k.music(t).Speaker.Volume == 65 })

	speakers := call[[]domain.Speaker](t, k, http.MethodGet, "/api/music/speakers", nil)
	if len(speakers) != 2 || !speakers[0].Active || speakers[1].ID != "ipad" {
		t.Errorf("speakers = %+v", speakers)
	}
	call[any](t, k, http.MethodPut, "/api/music/speaker", map[string]any{"id": "ipad"})
	eventually(t, "the other speaker", func() bool { return k.music(t).Speaker.Name == "Kitchen ipad" })

	call[any](t, k, http.MethodDelete, "/api/music/accounts/id-Alex", nil)
	if m := k.music(t); m.Connected || m.Title != "" || len(m.Accounts) != 0 {
		t.Errorf("after disconnecting = %+v", m)
	}
	if _, err := os.Stat(filepath.Join(k.dir, "spotify.json")); !os.IsNotExist(err) {
		t.Errorf("the sign-in is still stored: %v", err)
	}
}

func TestSpotifySignInIsRefreshedAndExpires(t *testing.T) {
	k := start(t)
	k.connectMusic(t)
	info, err := os.Stat(filepath.Join(k.dir, "spotify.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("sign-in file = %v %v, want mode 600", info, err)
	}
	for range 2 { // Spotify replaces the refresh token every time
		k.clock.Advance(2 * time.Hour)
		call[any](t, k, http.MethodPost, "/api/music/control/play", nil)
	}
	k.remote.spotify.set(func(f *spotifyFake) {
		if f.tokens != 3 {
			t.Errorf("%d tokens, want 3", f.tokens)
		}
		f.expired = true
	})
	k.clock.Advance(180 * 24 * time.Hour)
	if code, body := k.send(t, http.MethodPost, "/api/music/control/play", nil); code != 409 || !strings.Contains(string(body), "connect Spotify first") {
		t.Errorf("expired sign-in = %d %s", code, body)
	}
	if m := k.music(t); m.Connected || len(m.Accounts) != 1 || !m.Accounts[0].Expired {
		t.Errorf("music = %+v, the screen should offer to sign in again", m)
	}
	if code, _ := k.send(t, http.MethodPut, "/api/music/account", map[string]any{"id": "id-Alex"}); code != 409 {
		t.Errorf("choosing an expired account = %d, want 409", code)
	}
	k.remote.spotify.set(func(f *spotifyFake) { f.expired = false })
	k.connectMusic(t)
	if got := k.accounts(t); got != "Alex*" {
		t.Errorf("accounts = %s, want no second entry", got)
	}
}

func TestSpotifyProblems(t *testing.T) {
	k := start(t)
	k.connectMusic(t)
	k.remote.spotify.set(func(f *spotifyFake) { f.idle = true })
	if code, body := k.send(t, http.MethodPost, "/api/music/control/play", nil); code != 409 || !strings.Contains(string(body), "choose a speaker") {
		t.Errorf("no speaker = %d %s", code, body)
	}
	k.remote.spotify.set(func(f *spotifyFake) { f.limited = true })
	if code, _ := k.send(t, http.MethodPost, "/api/music/control/play", nil); code != 503 {
		t.Errorf("too many requests = %d, want 503", code)
	}
	if !k.music(t).Connected {
		t.Error("a temporary problem must not end the sign-in")
	}
}

// arrive signs in with a code, and expects Spotify to lead back to this address.
func (k kitchen) arrive(t *testing.T, code, want string) {
	t.Helper()
	_, page := k.location(t, "/api/music/login")
	k.remote.spotify.set(func(f *spotifyFake) { f.challenge = page.Query().Get("code_challenge") })
	if _, to := k.location(t, "/api/music/callback?code="+code+"&state="+page.Query().Get("state")); to.String() != want {
		t.Errorf("callback = %s, want %s", to, want)
	}
}

// accounts lists the names of the Spotify accounts. The active one has a star.
func (k kitchen) accounts(t *testing.T) string {
	t.Helper()
	var names []string
	for _, a := range k.music(t).Accounts {
		if a.Active {
			a.Name += "*"
		}
		names = append(names, a.Name)
	}
	return strings.Join(names, " ")
}

func TestSpotifyAccountsOfTheHousehold(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.connectMusic(t)
	k.arrive(t, "sam", "/")
	expect := func(want, title string) {
		t.Helper()
		if got := k.accounts(t); got != want {
			t.Errorf("accounts = %s, want %s", got, want)
		}
		eventually(t, title, func() bool { return k.music(t).Title == title })
	}
	expect("Alex Sam*", "Track 1 of Sam")
	use := func(id string) int {
		code, _ := k.send(t, http.MethodPut, "/api/music/account", map[string]any{"id": id})
		return code
	}
	if code := use("id-Alex"); code != 204 {
		t.Errorf("choose = %d", code)
	}
	expect("Alex* Sam", "Track 1")
	if code := use("id-Nobody"); code != 404 {
		t.Errorf("choose a stranger = %d, want 404", code)
	}

	k.clock.Advance(2 * time.Hour) // the tokens of both are refreshed on their own
	call[any](t, k, http.MethodPost, "/api/music/control/play", nil)
	use("id-Sam")
	call[any](t, k, http.MethodPost, "/api/music/control/next", nil)
	expect("Alex Sam*", "Track 2 of Sam")

	call[any](t, k, http.MethodDelete, "/api/music/accounts/id-Alex", nil)
	expect("Sam*", "Track 2 of Sam")
	call[any](t, k, http.MethodDelete, "/api/music/accounts/id-Sam", nil)
	expect("", "")
	if k.music(t).Connected {
		t.Error("still connected")
	}
}

func TestSpotifyAccountsMustBeRegistered(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	_, stop := k.hub.Subscribe()
	defer stop()
	k.remote.spotify.set(func(f *spotifyFake) { f.stranger = "Sam" })
	k.arrive(t, "sam", "/?music=unknown")
	if m := k.music(t); m.Connected || len(m.Accounts) != 0 {
		t.Errorf("after the refusal = %+v", m)
	}
	k.arrive(t, "good", "/")
	k.arrive(t, "sam", "/?music=unknown")
	if got := k.accounts(t); got != "Alex*" {
		t.Errorf("accounts = %s, want the one from before", got)
	}

	k.remote.spotify.set(func(f *spotifyFake) { f.stranger = "Alex" }) // removed from the dashboard later
	if code, body := k.send(t, http.MethodPost, "/api/music/control/play", nil); code != 409 || !strings.Contains(string(body), "User Management") {
		t.Errorf("refused later = %d %s, want the reason", code, body)
	}
	if m := k.music(t); m.Problem == "" {
		t.Errorf("music = %+v, want the problem", m)
	}
	k.remote.spotify.set(func(f *spotifyFake) { f.stranger = "" })
	call[any](t, k, http.MethodPost, "/api/music/control/play", nil)
	eventually(t, "no more problem", func() bool { return k.music(t).Problem == "" })
}

// Before a household could have several accounts, the file had only the tokens of one.
func TestSpotifySignInOfAnOlderVersion(t *testing.T) {
	k := start(t, file{"spotify.json", `{"access_token":"access-Alex-1","refresh_token":"refresh-Alex-1","expires":"2026-12-25T10:00:00Z"}`})
	k.remote.spotify.set(func(f *spotifyFake) { f.tokens, f.newest, f.track, f.speaker = 1, map[string]int{"Alex": 1}, 1, "tv" })
	if m := k.music(t); !m.Connected || k.accounts(t) != "Spotify account*" {
		t.Errorf("music = %+v, want the account to stay connected", m)
	}
	call[any](t, k, http.MethodPost, "/api/music/control/play", nil)
	k.runJobs(t)
	eventually(t, "the name of the account", func() bool { return k.accounts(t) == "Alex*" })
	k.arrive(t, "sam", "/")
	call[any](t, k, http.MethodPut, "/api/music/account", map[string]any{"id": "id-Alex"})
	k.arrive(t, "good", "/")
	if got := k.accounts(t); got != "Alex* Sam" {
		t.Errorf("accounts = %s, want the same one after signing in again", got)
	}
}

func TestSpotifyProblemBelongsToOneAccount(t *testing.T) {
	k := start(t) // without runJobs, nobody asks what plays: a command or signing in has to be enough
	k.connectMusic(t)
	refuse := func(person string) {
		t.Helper()
		k.remote.spotify.set(func(f *spotifyFake) { f.stranger = "Alex" })
		k.send(t, http.MethodPost, "/api/music/control/play", nil)
		if k.music(t).Problem == "" {
			t.Error("no problem, although Spotify refuses the account")
		}
		k.remote.spotify.set(func(f *spotifyFake) { f.stranger = person })
	}
	refuse("")
	call[any](t, k, http.MethodPost, "/api/music/control/play", nil)
	if problem := k.music(t).Problem; problem != "" {
		t.Errorf("after a command that worked: %s", problem)
	}
	refuse("")
	call[any](t, k, http.MethodGet, "/api/music/speakers", nil)
	if problem := k.music(t).Problem; problem != "" {
		t.Errorf("after the speakers: %s", problem)
	}
	refuse("")
	k.arrive(t, "good", "/")
	if problem := k.music(t).Problem; problem != "" {
		t.Errorf("after signing in again: %s", problem)
	}

	// Somebody chooses another account while Spotify still thinks about the first one.
	k.arrive(t, "sam", "/")
	call[any](t, k, http.MethodPut, "/api/music/account", map[string]any{"id": "id-Alex"})
	asked, answer := make(chan struct{}), make(chan struct{})
	k.remote.spotify.set(func(f *spotifyFake) {
		f.stranger = "Alex"
		f.wait = func() { close(asked); <-answer }
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		k.send(t, http.MethodPost, "/api/music/control/play", nil)
	}()
	<-asked
	k.remote.spotify.set(func(f *spotifyFake) { f.wait = nil })
	call[any](t, k, http.MethodPut, "/api/music/account", map[string]any{"id": "id-Sam"})
	close(answer)
	<-done
	if m := k.music(t); m.Problem != "" || k.accounts(t) != "Alex Sam*" {
		t.Errorf("music = %+v, want no problem for Sam", m)
	}
}

func TestSpotifyLimitIsKept(t *testing.T) {
	k := start(t)
	k.runJobs(t)
	k.connectMusic(t)
	eventually(t, "the current track", func() bool { return k.music(t).Title == "Track 1" })
	requests := 0
	k.remote.spotify.set(func(f *spotifyFake) { f.limited, requests = true, f.requests })
	play := func() (int, string) {
		code, body := k.send(t, http.MethodPost, "/api/music/control/play", nil)
		return code, string(body)
	}
	play() // Spotify asks for a break of 20 seconds
	k.clock.Advance(19500 * time.Millisecond)
	for range 3 {
		if code, body := play(); code != 503 || !strings.Contains(body, "wait 1s") {
			t.Errorf("tap during the break = %d %s", code, body)
		}
	}
	k.remote.spotify.set(func(f *spotifyFake) {
		if f.limited = false; f.requests != requests+1 {
			t.Errorf("%d requests during the break, want none", f.requests-requests-1)
		}
	})
	k.clock.Advance(time.Second)
	if code, body := play(); code != 204 {
		t.Errorf("after the break = %d %s", code, body)
	}
}

func TestSpotifySignInFails(t *testing.T) {
	k := start(t)
	_, stop := k.hub.Subscribe()
	defer stop()
	challenge := ""
	login := func() string {
		_, page := k.location(t, "/api/music/login")
		challenge = page.Query().Get("code_challenge")
		k.remote.spotify.set(func(f *spotifyFake) { f.challenge = challenge })
		return page.Query().Get("state")
	}
	expect := func(what, query, want string) {
		t.Helper()
		if code, to := k.location(t, "/api/music/callback?"+query); code != http.StatusFound || to.String() != want {
			t.Errorf("%s = %d %s, want %s", what, code, to, want)
		}
	}
	const failed = "/?music=failed"
	expect("made-up sign-in", "code=good&state=made-up", failed)
	expect("wrong code", "code=bad&state="+login(), failed)

	state := login()
	expect("no code", "state="+state, failed)
	expect("no code, second try", "code=good&state="+state, failed)
	state = login()
	expect("cancelled", "error=access_denied&state="+state, "/")
	expect("cancelled, second try", "code=good&state="+state, failed)
	expect("problem at Spotify", "error=server_error&state="+login(), failed)

	state = login()
	k.clock.Advance(11 * time.Minute)
	expect("too late", "code=good&state="+state, failed)
	if k.music(t).Connected {
		t.Error("connected without a sign-in")
	}

	oldest := login()
	k.clock.Advance(time.Second)
	kept := login()
	keptChallenge := challenge
	for range 15 {
		k.clock.Advance(time.Second)
		login()
	}
	k.remote.spotify.set(func(f *spotifyFake) { f.challenge = keptChallenge })
	expect("one of too many sign-ins", "code=good&state="+oldest, failed)
	expect("the oldest that is kept", "code=good&state="+kept, "/")
}

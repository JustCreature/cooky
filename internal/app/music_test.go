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

// spotifyFake plays both the sign-in server and the player of Spotify.
type spotifyFake struct {
	mu        sync.Mutex
	stranger  bool   // the account is not registered in the dashboard
	challenge string // from the sign-in page
	tokens    int    // number of tokens given out; only the newest pair is valid
	expired   bool   // the sign-in is older than six months
	limited   bool
	idle      bool // no speaker is active
	playing   bool
	speaker   string
	volume    int
	track     int
	requests  int
}

func (f *spotifyFake) set(change func(*spotifyFake)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

func (f *spotifyFake) signIn(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	valid := r.FormValue("client_id") == "client"
	switch r.FormValue("grant_type") {
	case "authorization_code":
		sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
		valid = valid && r.FormValue("code") == "good" && base64.RawURLEncoding.EncodeToString(sum[:]) == f.challenge
	case "refresh_token":
		valid = valid && !f.expired && r.FormValue("refresh_token") == fmt.Sprint("refresh-", f.tokens)
	}
	if !valid {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
		return
	}
	f.tokens++
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token": fmt.Sprint("access-", f.tokens), "refresh_token": fmt.Sprint("refresh-", f.tokens), "expires_in": 3600,
	})
}

func (f *spotifyFake) player(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != fmt.Sprint("Bearer access-", f.tokens) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	f.requests++
	if f.stranger {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("Check settings on https://developer.spotify.com/dashboard, the user may not be registered."))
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
				"name": fmt.Sprint("Track ", f.track), "duration_ms": 200_000,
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
	if page.Path != "/authorize" || query.Get("redirect_uri") != "https://kitchen.example/api/music/callback" || query.Get("code_challenge_method") != "S256" {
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

	call[any](t, k, http.MethodDelete, "/api/music/connection", nil)
	if m := k.music(t); m.Connected || m.Title != "" {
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
	if k.music(t).Connected {
		t.Error("the screen should offer to connect again")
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

func TestSpotifyAccountsMustBeRegistered(t *testing.T) {
	k := start(t)
	_, stop := k.hub.Subscribe()
	defer stop()
	arrive := func(want string, connected bool) {
		t.Helper()
		_, page := k.location(t, "/api/music/login")
		k.remote.spotify.set(func(f *spotifyFake) { f.challenge = page.Query().Get("code_challenge") })
		if _, to := k.location(t, "/api/music/callback?code=good&state="+page.Query().Get("state")); to.String() != want {
			t.Errorf("callback = %s, want %s", to, want)
		}
		if got := k.music(t).Connected; got != connected {
			t.Errorf("connected = %v, want %v", got, connected)
		}
	}
	k.remote.spotify.set(func(f *spotifyFake) { f.stranger = true })
	arrive("/?music=unknown", false)
	k.remote.spotify.set(func(f *spotifyFake) { f.stranger = false })
	arrive("/", true)

	k.remote.spotify.set(func(f *spotifyFake) { f.stranger = true }) // removed from the dashboard later
	if code, body := k.send(t, http.MethodPost, "/api/music/control/play", nil); code != 409 || !strings.Contains(string(body), "User Management") {
		t.Errorf("refused later = %d %s, want the reason", code, body)
	}

	// The account from before stays connected.
	before, err := os.ReadFile(filepath.Join(k.dir, "spotify.json"))
	if err != nil {
		t.Fatal(err)
	}
	arrive("/?music=unknown", true)
	if after, _ := os.ReadFile(filepath.Join(k.dir, "spotify.json")); string(after) != string(before) {
		t.Error("the refused account replaced the one before")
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

package app_test

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/app"
	"github.com/JustCreature/cooky/internal/config"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/handler"
	"github.com/JustCreature/cooky/internal/repo"
)

// kitchen is the whole real application on a real port with a temporary database.
// Only the clock and third-party services are fake.
type kitchen struct {
	*httptest.Server
	hub    *events.Hub
	conn   *sql.DB
	clock  *clock
	remote *remote
	stop   context.CancelFunc // tells the app that the server is stopping
	app    *app.App
	dir    string // data directory
}

type clock struct{ now atomic.Pointer[time.Time] }

func (c *clock) Now() time.Time          { return *c.now.Load() }
func (c *clock) Set(t time.Time)         { c.now.Store(&t) }
func (c *clock) Advance(d time.Duration) { c.Set(c.Now().Add(d)) }

// remote plays all third-party services.
type remote struct {
	down     atomic.Bool
	weather  atomic.Int32 // number of weather requests
	pictures atomic.Int32 // number of picture requests
	pale     atomic.Int32 // so many of the first pictures are black and white
	refused  atomic.Int32 // number of requests while down
	gemini   geminiFake
	telegram telegramFake
	spotify  spotifyFake
	calendar atomic.Bool // there is a Google calendar
	photo    []byte
	photoIDs atomic.Int32
	photos   sync.Map         // more photos that Telegram has, by name
	together *sync.WaitGroup  // when set, YouTube answers after this many requests for a title have arrived
	live     http.HandlerFunc // conversations by voice; without it, Gemini cannot talk
	store    fileStore        // files that are too large for a question to Gemini
}

func (f *remote) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case f.down.Load():
		f.refused.Add(1)
		http.Error(w, "down", http.StatusBadGateway)
	case r.URL.Path == "/v1/forecast":
		f.weather.Add(1)
		_, _ = io.WriteString(w, `{"current":{"temperature_2m":7.6,"weather_code":3}}`)
	case strings.HasPrefix(r.URL.Path, "/seed/"):
		w.Header().Set("Content-Type", "image/webp")
		_, _ = w.Write(backdrop(r.URL.Path, f.pictures.Add(1) > f.pale.Load()))
	case strings.HasPrefix(r.URL.Path, "/api/v2/product/"):
		foodFacts(w, r)
	case r.URL.Path == "/secret/basic.ics" && f.calendar.Load():
		_, _ = io.WriteString(w, googleCalendar)
	case r.URL.Path == "/partner/basic.ics" && f.calendar.Load():
		_, _ = io.WriteString(w, partnerCalendar)
	case r.URL.Path == "/api/token":
		f.spotify.signIn(w, r)
	case strings.HasPrefix(r.URL.Path, "/v1/me"):
		f.spotify.player(w, r)
	case r.URL.Path == "/oembed", strings.HasPrefix(r.URL.Path, "/vi/"):
		f.youTube(w, r)
	case strings.HasPrefix(r.URL.Path, "/file/botsecret-token/"):
		f.telegramFile(w, r)
	case r.URL.Path == "/images/miso.jpg":
		_, _ = w.Write(f.photo)
	case strings.HasPrefix(r.URL.Path, "/ws/") && f.live != nil:
		f.live(w, r)
	case strings.HasPrefix(r.URL.Path, "/upload/v1beta/"), strings.HasPrefix(r.URL.Path, "/v1beta/files/"):
		f.store.ServeHTTP(w, r)
	case strings.HasPrefix(r.URL.Path, "/v1beta/"):
		f.gemini.ServeHTTP(w, r)
	case strings.HasPrefix(r.URL.Path, "/botsecret-token/"):
		f.telegram.ServeHTTP(w, r)
	default:
		http.NotFound(w, r)
	}
}

// start also lets the test run in parallel: every kitchen has its own server, database and fakes.
// The files are in its data folder before it starts.
func start(t *testing.T, files ...file) kitchen {
	t.Helper()
	t.Parallel()
	return startAlone(t, files...)
}

type file struct{ name, content string }

// startAlone is for tests that change something global. They run before all parallel tests continue.
func startAlone(t *testing.T, files ...file) kitchen {
	t.Helper()
	fake := &remote{photo: photo(t, ""), store: fileStore{kept: map[string]int{}}}
	external := httptest.NewServer(fake)
	clk := &clock{}
	clk.Set(time.Date(2026, 12, 25, 17, 42, 0, 0, time.UTC)) // 18:42 in Berlin

	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.DataDir, cfg.WeatherURL, cfg.PhotosURL = t.TempDir(), external.URL, external.URL
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(cfg.DataDir, f.name), []byte(f.content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	conn, err := repo.Open(t.Context(), cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	cfg.GeminiURL, cfg.GeminiKey = external.URL, "test-key"
	cfg.FactsURL = external.URL
	cfg.YouTubeURL, cfg.YTImageURL, cfg.YTDLP = external.URL, external.URL, fakeYTDLP(t)
	cfg.SpotifyAccountsURL, cfg.SpotifyURL, cfg.SpotifyClientID = external.URL, external.URL, "client"
	cfg.PublicURL = "https://kitchen.example"
	cfg.CalendarURLs = []string{external.URL + "/secret/basic.ics", external.URL + "/missing.ics", external.URL + "/partner/basic.ics"}
	cfg.Gemini = config.Models{
		Strong: []string{"first", "second"}, Spoken: []string{"spoken"}, Fast: []string{"fast"}, Decision: []string{"decide"},
		Live: []string{"talker"}, Listening: []string{"listener"}, Speech: []string{"speech"},
	}
	cfg.NotePause = 0
	cfg.TelegramURL, cfg.TelegramToken, cfg.TelegramUserIDs = external.URL, "secret-token", []int64{partnerA, partnerB}
	ctx, stop := context.WithCancel(t.Context())
	a, err := app.New(ctx, cfg, conn, http.NotFoundHandler(), clk.Now)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Handler)
	t.Cleanup(func() {
		stop()
		a.Hub.Close()
		srv.Close()
		external.Close()
		a.Journal.Close() // conversations can still go on for a moment
		_ = conn.Close()
	})
	return kitchen{srv, a.Hub, conn, clk, fake, stop, a, cfg.DataDir}
}

// send makes a request with an optional JSON body and returns the status and raw answer.
func (k kitchen) send(t *testing.T, method, path string, body any) (int, []byte) {
	t.Helper()
	var payload bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&payload).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	return k.roundTrip(t, method, path, &payload, nil)
}

// call is send for requests that must succeed; it decodes the answer.
func call[T any](t *testing.T, k kitchen, method, path string, body any) T {
	t.Helper()
	status, raw := k.send(t, method, path, body)
	if status >= 300 {
		t.Fatalf("%s %s = %d %s", method, path, status, raw)
	}
	var out T
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("%s %s: %v in %s", method, path, err, raw)
		}
	}
	return out
}

func (k kitchen) roundTrip(t *testing.T, method, path string, body io.Reader, header http.Header) (int, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, k.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	for key, values := range header {
		req.Header[key] = values
	}
	res, err := k.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, raw
}

// do is a request without a body whose answer is a flat JSON object.
func (k kitchen) do(t *testing.T, method, path string, header http.Header) (int, map[string]string) {
	t.Helper()
	status, answer := k.roundTrip(t, method, path, nil, header)
	raw := map[string]any{}
	_ = json.Unmarshal(answer, &raw) // some rejected requests have plain text bodies
	body := map[string]string{}
	for key, value := range raw {
		body[key] = fmt.Sprint(value)
	}
	return status, body
}

func TestHealthAndUnknownRoute(t *testing.T) {
	a := start(t)
	if code, body := a.do(t, http.MethodGet, "/api/health", nil); code != 200 || body["status"] != "ok" {
		t.Errorf("health = %d %v", code, body)
	}
	if code, _ := a.do(t, http.MethodGet, "/api/nope", nil); code != 404 {
		t.Errorf("unknown route = %d, want 404", code)
	}
}

func TestBackup(t *testing.T) {
	a := start(t)
	var latest string
	for range 16 {
		code, body := a.do(t, http.MethodPost, "/api/admin/backup", nil)
		if code != 201 {
			t.Fatalf("status = %d %v", code, body)
		}
		latest = body["path"]
	}
	if files, _ := filepath.Glob(filepath.Join(filepath.Dir(latest), "*.db")); len(files) != 14 {
		t.Errorf("kept %d snapshots, want 14", len(files))
	}
	snapshot, err := repo.Open(t.Context(), latest)
	if err != nil {
		t.Fatalf("newest snapshot does not open: %v", err)
	}
	defer func() { _ = snapshot.Close() }()
	var profiles int
	if err := snapshot.QueryRowContext(t.Context(), "SELECT count(*) FROM household_profiles").Scan(&profiles); err != nil || profiles != 2 {
		t.Errorf("snapshot has %d profiles (err %v), want 2", profiles, err)
	}

	foreign := http.Header{"Origin": {"https://evil.example"}}
	if code, _ := a.do(t, http.MethodPost, "/api/admin/backup", foreign); code != 403 {
		t.Errorf("cross-origin status = %d, want 403", code)
	}
}

func TestOverlappingBackups(t *testing.T) {
	a := start(t)
	_, body := a.do(t, http.MethodPost, "/api/admin/backup", nil)
	dir := filepath.Dir(body["path"])
	for i := range 300 { // enough old snapshots to keep every request busy removing them
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("kitchen-2000-%03d.db", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	codes := make(chan int)
	for range 4 {
		go func() {
			res, err := a.Client().Post(a.URL+"/api/admin/backup", "", nil) //nolint:noctx // ends with the server
			if err != nil {
				codes <- 0
				return
			}
			_ = res.Body.Close()
			codes <- res.StatusCode
		}()
	}
	for range 4 {
		if code := <-codes; code != 201 {
			t.Errorf("status = %d, want 201", code)
		}
	}
}

func TestInternalErrorsAreHidden(t *testing.T) {
	a := start(t)
	_ = a.conn.Close()
	code, body := a.do(t, http.MethodGet, "/api/health", nil)
	if code != 500 || body["detail"] != "internal error" {
		t.Errorf("got %d %v", code, body)
	}
}

func TestAPIDocumentation(t *testing.T) {
	a := start(t)
	for _, path := range []string{"/api/docs", "/api/openapi.json"} {
		if code, _ := a.do(t, http.MethodGet, path, nil); code != 200 {
			t.Errorf("%s = %d, want 200", path, code)
		}
	}
	want, err := handler.Spec()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("../../docs/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Error("docs/openapi.yaml is stale: run make openapi")
	}
}

func TestEventStream(t *testing.T) {
	a := start(t)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, a.URL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()

	lines := make(chan string)
	go func() {
		defer close(lines)
		for sc := bufio.NewScanner(res.Body); sc.Scan(); {
			if strings.HasPrefix(sc.Text(), "data: ") {
				lines <- sc.Text()
			}
		}
	}()
	expect := func(want string) {
		t.Helper()
		select {
		case got := <-lines:
			if got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for %q", want)
		}
	}
	expect(`data: {"type":"connected"}`)
	a.hub.Publish("tasks")
	expect(`data: {"type":"tasks"}`)
	a.hub.Close() // the server shuts down: the stream must end
	expect("")
}

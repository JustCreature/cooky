package handler_test

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/handler"
	"github.com/JustCreature/cooky/internal/repo"
	"github.com/JustCreature/cooky/internal/service"
)

type app struct {
	*httptest.Server
	hub  *events.Hub
	conn *sql.DB
}

// start runs the real handler on a real port with a real temporary database.
func start(t *testing.T) app {
	t.Helper()
	dir := t.TempDir()
	conn, err := repo.Open(t.Context(), filepath.Join(dir, "kitchen.db"))
	if err != nil {
		t.Fatal(err)
	}
	hub := events.NewHub()
	srv := httptest.NewServer(handler.New(handler.Deps{
		System: service.NewSystem(repo.NewSystem(conn), filepath.Join(dir, "backups")),
		Hub:    hub,
		Web:    http.NotFoundHandler(),
	}))
	t.Cleanup(func() {
		hub.Close()
		srv.Close()
		_ = conn.Close()
	})
	return app{srv, hub, conn}
}

func (a app) do(t *testing.T, method, path string, header http.Header) (int, map[string]string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, a.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = header
	res, err := a.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&raw) // some rejected requests have plain text bodies
	body := map[string]string{}
	for k, v := range raw {
		body[k] = fmt.Sprint(v)
	}
	return res.StatusCode, body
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

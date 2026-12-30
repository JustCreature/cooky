package main

import (
	"bytes"
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A stand-in for rclone that knows "copy" with local folders. It fails when the remote is called "broken",
// and as long as the file "offline" has lines: each try takes one away.
const fakeRclone = `#!/bin/sh
case "$3" in broken*) echo "directory not found" >&2; exit 3 ;; esac
if [ -s "$HOME/offline" ]; then sed -i.old 1d "$HOME/offline"; echo "no such host" >&2; exit 1; fi
[ "$1" = copy ] && mkdir -p "$3" && cp -R "$2/." "$3"
`

// TestBackupScript runs scripts/backup.sh with the real binary, as "make backup" and the nightly jobs do.
func TestBackupScript(t *testing.T) {
	root := t.TempDir()
	write := func(name, text string, mode os.FileMode) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
	}
	script, err := os.ReadFile("../../scripts/backup.sh")
	if err != nil {
		t.Fatal(err)
	}
	write("scripts/backup.sh", string(script), 0o700)
	write("tools/rclone", fakeRclone, 0o700)
	write("tools/sleep", "#!/bin/sh\n", 0o700)
	write("data/uploads/soup.jpg", "a photo", 0o600)
	write("data/media/reel.mp4", "a video", 0o600)
	write("data/journal/2026-12-30.jsonl", "private talk", 0o600)
	//nolint:gosec // fixed arguments, only the target folder varies
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", filepath.Join(root, "bin/cooky"), ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}

	drive := filepath.Join(root, "drive")
	run := func(remote string, env ...string) (string, error) {
		write(".env", "DATA_DIR=./data\nRCLONE_REMOTE='"+remote+"'\n", 0o600)
		cmd := exec.CommandContext(t.Context(), filepath.Join(root, "scripts/backup.sh")) //nolint:gosec // our own script
		// Only these variables, so that the settings of the developer do not leak in.
		cmd.Env = append(env, "PATH="+filepath.Join(root, "tools")+":/usr/bin:/bin", "HOME="+root)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	snapshots := func(dir string) []string {
		found, err := filepath.Glob(filepath.Join(dir, "backups", "kitchen-*.db"))
		if err != nil {
			t.Fatal(err)
		}
		return found
	}

	if out, err := run(""); err == nil {
		t.Fatalf("there is no database yet:\n%s", out)
	}
	live := filepath.Join(root, "data/kitchen.db")
	if _, err := os.Stat(live); !os.IsNotExist(err) {
		t.Fatalf("a backup must not create the database: %v", err)
	}
	database(t, live, "PRAGMA journal_mode = WAL; PRAGMA user_version = 1; CREATE TABLE old_version (id INTEGER)")

	if out, err := run(""); err != nil {
		t.Fatalf("without a remote: %v\n%s", err, out)
	}
	if _, err := os.Stat(drive); len(snapshots(filepath.Join(root, "data"))) != 1 || !os.IsNotExist(err) {
		t.Fatalf("without a remote: want one local snapshot and no upload, drive: %v", err)
	}

	if out, err := run("broken:kitchen"); err == nil {
		t.Fatalf("a failed upload must fail the script, or nobody notices it:\n%s", out)
	}

	if out, err := run(drive); err != nil {
		t.Fatalf("with a remote: %v\n%s", err, out)
	}
	local := snapshots(filepath.Join(root, "data"))
	if len(local) != 3 || len(snapshots(drive)) != 3 {
		t.Fatalf("local snapshots %v, uploaded %v; want 3 each", local, snapshots(drive))
	}
	newest := filepath.Base(local[len(local)-1])
	for _, name := range []string{"uploads/soup.jpg", "media/reel.mp4", "backups/" + newest} {
		uploaded, err := os.ReadFile(filepath.Join(drive, name)) //nolint:gosec // a file of this test
		if err != nil {
			t.Fatal(err)
		}
		original, err := os.ReadFile(filepath.Join(root, "data", name)) //nolint:gosec // a file of this test
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(uploaded, original) {
			t.Errorf("%s was not uploaded completely", name)
		}
	}
	if _, err := os.Stat(filepath.Join(drive, "journal")); !os.IsNotExist(err) {
		t.Errorf("the journal must stay on this computer: %v", err)
	}
	// The app that uses the database may be older than the program that makes the backup.
	for _, path := range []string{live, filepath.Join(drive, "backups", newest)} {
		if version := database(t, path, ""); version != 1 {
			t.Errorf("%s was migrated to version %d", path, version)
		}
	}

	// A laptop that has just woken up is offline for a moment.
	write("offline", "1\n2\n", 0o600)
	if out, err := run(drive); err == nil {
		t.Errorf("by hand, one try is enough:\n%s", out)
	}
	write("offline", "1\n2\n", 0o600)
	if out, err := run(drive, "BACKUP_TRIES=3"); err != nil {
		t.Errorf("the network is back at the third try: %v\n%s", err, out)
	}
	if n := len(snapshots(filepath.Join(root, "data"))); n != 5 {
		t.Errorf("%d snapshots, want 5: trying again must not write more of them", n)
	}

	// What the caller sets wins over .env, also when it is empty.
	database(t, filepath.Join(root, "it's $HOME/kitchen.db"), "CREATE TABLE other (id INTEGER)")
	if out, err := run(drive, "DATA_DIR=./it's $HOME", "RCLONE_REMOTE="); err != nil {
		t.Errorf("another folder: %v\n%s", err, out)
	}
	if other, all := snapshots(filepath.Join(root, "it's $HOME")), snapshots(filepath.Join(root, "data")); len(other) != 1 || len(all) != 5 {
		t.Errorf("snapshots of the other folder %v, of the usual one %v; want 1 and 5", other, all)
	}
	if n := len(snapshots(drive)); n != 5 {
		t.Errorf("%d snapshots in the drive, want 5", n)
	}
}

// database runs a script on a database file and returns the version of its schema.
func database(t *testing.T, path, script string) int {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(t.Context(), script); err != nil {
		t.Fatal(err)
	}
	var version int
	if err := conn.QueryRowContext(t.Context(), "PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	return version
}

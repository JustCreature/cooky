package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A stand-in for rclone that knows "copy" with local folders. It fails when the remote is called "broken".
const fakeRclone = `#!/bin/sh
case "$3" in broken*) echo "directory not found" >&2; exit 3 ;; esac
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
	write("data/uploads/soup.jpg", "a photo", 0o600)
	//nolint:gosec // fixed arguments, only the target folder varies
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", filepath.Join(root, "bin/cooky"), ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}

	drive := filepath.Join(root, "drive")
	run := func(remote string) (string, error) {
		write(".env", "RCLONE_REMOTE="+remote+"\n", 0o600)
		cmd := exec.CommandContext(t.Context(), filepath.Join(root, "scripts/backup.sh")) //nolint:gosec // our own script
		// Only these variables, so that the settings of the developer do not leak in.
		cmd.Env = []string{"PATH=" + filepath.Join(root, "tools") + ":/usr/bin:/bin", "HOME=" + root}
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
	for _, name := range []string{"uploads/soup.jpg", "backups/" + newest} {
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
}

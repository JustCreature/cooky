// Package service holds the business logic. It knows nothing about HTTP or SQL.
package service

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/JustCreature/cooky/internal/repo"
)

const backupsToKeep = 14

// System covers health checks and backups.
type System struct {
	repo      *repo.System
	backupDir string
	snapshot  sync.Mutex // one at a time, because the file name is only unique per microsecond
}

// NewSystem returns a System service that stores backups in backupDir.
func NewSystem(r *repo.System, backupDir string) *System {
	return &System{repo: r, backupDir: backupDir}
}

// Health returns an error when the app cannot do its job.
func (s *System) Health(ctx context.Context) error { return s.repo.Ping(ctx) }

// Backup writes a new snapshot, removes the oldest ones and returns the new path.
func (s *System) Backup(ctx context.Context) (string, error) {
	if err := os.MkdirAll(s.backupDir, 0o750); err != nil {
		return "", fmt.Errorf("create backup directory: %w", err)
	}
	path, err := s.writeSnapshot(ctx)
	if err != nil {
		return "", err
	}
	return path, s.prune()
}

func (s *System) writeSnapshot(ctx context.Context) (string, error) {
	s.snapshot.Lock()
	defer s.snapshot.Unlock()
	name := "kitchen-" + time.Now().UTC().Format("20060102-150405.000000") + ".db"
	path := filepath.Join(s.backupDir, name)
	return path, s.repo.SnapshotTo(ctx, path)
}

func (s *System) prune() error {
	files, err := filepath.Glob(filepath.Join(s.backupDir, "kitchen-*.db"))
	if err != nil {
		return fmt.Errorf("list backups: %w", err)
	}
	slices.Sort(files) // names start with a timestamp, so oldest first
	for len(files) > backupsToKeep {
		// A backup that runs at the same time, also from the command line, may have removed it already.
		if err := os.Remove(files[0]); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove old backup: %w", err)
		}
		files = files[1:]
	}
	return nil
}

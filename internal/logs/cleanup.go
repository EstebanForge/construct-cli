// Package logs provides log rotation and cleanup helpers.
package logs

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/EstebanForge/construct-cli/internal/config"
)

const cleanupMarkerFile = ".logs_cleanup_last_run"

// RunCleanupIfDue removes old logs based on maintenance settings.
func RunCleanupIfDue(cfg *config.Config) {
	if cfg == nil || !cfg.Maintenance.CleanupEnabled {
		return
	}

	interval := time.Duration(cfg.Maintenance.CleanupIntervalSeconds) * time.Second
	if interval <= 0 {
		interval = 24 * time.Hour
	}

	now := time.Now()
	configDir := config.GetConfigDir()
	if err := os.MkdirAll(configDir, 0755); err != nil {
		return
	}

	markerPath := filepath.Join(configDir, cleanupMarkerFile)
	shouldRun := true

	if data, err := os.ReadFile(markerPath); err == nil {
		if lastRun, err := parseMarkerTimestamp(string(data)); err == nil {
			if now.Sub(lastRun) < interval {
				shouldRun = false
			}
		}
	}

	if !shouldRun {
		return
	}

	cleanupLogs(cfg.Maintenance.LogRetentionDays, now)
	cleanupSandboxCaches(filepath.Join(config.GetConfigDir(), "home"), cfg.Maintenance.SandboxCacheStaleDays, now)
	if err := os.WriteFile(markerPath, []byte(strconv.FormatInt(now.Unix(), 10)), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to write cleanup marker: %v\n", err)
	}
}

func parseMarkerTimestamp(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, fmt.Errorf("empty marker")
	}
	seconds, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return time.Time{}, err
	}
	return time.Unix(seconds, 0), nil
}

// cacheTarget is one host-visible cache under the sandbox home and how to
// prune it. byEntries removes whole top-level trees (bun and npx extracted
// packages): the package manager only checks existence, so per-file pruning
// could leave a half-deleted package in place. File-based pruning is safe only
// where consumers tolerate missing content (npm _cacache re-downloads on
// miss). Installed packages (.npm-global, bun globals) are not listed here.
type cacheTarget struct {
	rel       string
	byEntries bool
}

var sandboxCacheTargets = []cacheTarget{
	{rel: filepath.Join(".npm", "_cacache")},
	{rel: filepath.Join(".npm", "_logs")},
	{rel: filepath.Join(".npm", "_npx"), byEntries: true},
	{rel: filepath.Join(".bun", "install", "cache"), byEntries: true},
}

// cleanupSandboxCaches removes cache entries whose write time predates
// staleDays inside the sandbox home. staleDays <= 0 disables the sweep.
func cleanupSandboxCaches(sandboxHome string, staleDays int, now time.Time) {
	if staleDays <= 0 {
		return
	}
	cutoff := now.Add(-time.Duration(staleDays) * 24 * time.Hour)
	for _, t := range sandboxCacheTargets {
		dir := filepath.Join(sandboxHome, t.rel)
		if t.byEntries {
			pruneStaleEntries(dir, cutoff)
		} else {
			pruneStaleFiles(dir, cutoff)
		}
	}
}

func pruneStaleFiles(dir string, cutoff time.Time) {
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error { //nolint:errcheck // best-effort sweep, unreadable root means nothing to prune
		if err != nil {
			return nil // unreadable entries: skip, never fail the sweep
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(path) //nolint:errcheck // best-effort sweep, nothing depends on the removal
		}
		return nil
	})
	pruneEmptyDirs(dir, cutoff)
}

// pruneStaleEntries removes whole top-level entries whose own mtime predates
// cutoff, so a package manager never sees a half-pruned tree.
func pruneStaleEntries(dir string, cutoff time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		_ = os.RemoveAll(filepath.Join(dir, e.Name())) //nolint:errcheck // best-effort sweep, nothing depends on the removal
	}
}

// pruneEmptyDirs removes empty cache directories whose own mtime predates
// cutoff, so directories a live install just created survive. os.Remove on a
// non-empty dir fails harmlessly, so occupied trees survive. The cache root is
// never removed.
func pruneEmptyDirs(root string, cutoff time.Time) {
	var dirs []string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error { //nolint:errcheck // best-effort sweep, unreadable root means nothing to prune
		if err == nil && d.IsDir() && path != root {
			if info, ierr := d.Info(); ierr == nil && info.ModTime().Before(cutoff) {
				dirs = append(dirs, path)
			}
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i]) //nolint:errcheck // best-effort sweep, nothing depends on the removal
	}
}

func cleanupLogs(retentionDays int, now time.Time) {
	if retentionDays <= 0 {
		return
	}

	logsDir := config.GetLogsDir()
	entries, err := os.ReadDir(logsDir)
	if err != nil {
		return
	}

	cutoff := now.Add(-time.Duration(retentionDays) * 24 * time.Hour)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			if err := os.Remove(filepath.Join(logsDir, entry.Name())); err != nil {
				fmt.Fprintf(os.Stderr, "Warning: failed to remove log file %s: %v\n", entry.Name(), err)
			}
		}
	}
}

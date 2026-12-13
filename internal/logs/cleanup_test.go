package logs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCleanupSandboxCaches(t *testing.T) {
	now := time.Now()
	root := t.TempDir()

	cases := []struct {
		rel  string
		age  time.Duration
		keep bool
	}{
		{filepath.Join(".npm", "_cacache", "content-v2", "sha512", "aa", "stale-blob"), 60 * 24 * time.Hour, false},
		{filepath.Join(".npm", "_cacache", "content-v2", "sha512", "bb", "fresh-blob"), time.Hour, true},
		{filepath.Join(".npm", "_logs", "old-run.log"), 60 * 24 * time.Hour, false},
		{filepath.Join(".bun", "install", "cache", "old-pkg.tar.gz"), 45 * 24 * time.Hour, false},
		{filepath.Join(".bun", "install", "cache", "new-pkg.tar.gz"), time.Hour, true},
		{filepath.Join(".npm", "_npx", "stalehash", "node_modules", "cli", "bin.js"), 60 * 24 * time.Hour, false},
		{filepath.Join(".npm", "_npx", "freshhash", "node_modules", "cli", "bin.js"), time.Hour, true},
		// Installed packages are not caches and must never be touched.
		{filepath.Join(".npm-global", "lib", "node_modules", "cli", "bin.js"), 90 * 24 * time.Hour, true},
	}

	for _, tc := range cases {
		path := filepath.Join(root, tc.rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
		stale := now.Add(-tc.age)
		if err := os.Chtimes(path, stale, stale); err != nil {
			t.Fatal(err)
		}
		// Entry-level pruning keys on the entry dir's own mtime.
		if strings.HasPrefix(tc.rel, filepath.Join(".npm", "_npx", "stalehash")) {
			if err := os.Chtimes(filepath.Join(root, ".npm", "_npx", "stalehash"), stale, stale); err != nil {
				t.Fatal(err)
			}
		}
	}

	cleanupSandboxCaches(root, 30, now)

	for _, tc := range cases {
		path := filepath.Join(root, tc.rel)
		_, err := os.Stat(path)
		if tc.keep && os.IsNotExist(err) {
			t.Errorf("%s should have survived the sweep", tc.rel)
		}
		if !tc.keep && err == nil {
			t.Errorf("%s should have been pruned", tc.rel)
		}
	}

	// A dir a live install just created and the cache root itself survive.
	freshDir := filepath.Join(root, ".npm", "_cacache", "content-v2", "sha512", "cc", "just-created")
	if err := os.MkdirAll(freshDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cacacheRoot := filepath.Join(root, ".npm", "_cacache")
	staleEmpty := filepath.Join(cacacheRoot, "content-v2", "sha512", "dd", "old-empty")
	if err := os.MkdirAll(staleEmpty, 0o755); err != nil {
		t.Fatal(err)
	}
	staleTime := now.Add(-60 * 24 * time.Hour)
	if err := os.Chtimes(staleEmpty, staleTime, staleTime); err != nil {
		t.Fatal(err)
	}

	cleanupSandboxCaches(root, 30, now)

	if _, err := os.Stat(freshDir); err != nil {
		t.Errorf("fresh empty dir must survive the sweep: %v", err)
	}
	if _, err := os.Stat(cacacheRoot); err != nil {
		t.Errorf("cache root must never be removed: %v", err)
	}
	if _, err := os.Stat(staleEmpty); !os.IsNotExist(err) {
		t.Errorf("stale empty dir should be pruned: %v", err)
	}
}

func TestCleanupSandboxCachesDisabled(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".npm", "_cacache", "blob")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	stale := time.Now().Add(-90 * 24 * time.Hour)
	if err := os.Chtimes(path, stale, stale); err != nil {
		t.Fatal(err)
	}

	cleanupSandboxCaches(root, 0, time.Now())

	if _, err := os.Stat(path); err != nil {
		t.Errorf("stale_days=0 must disable the sweep: %v", err)
	}
}

func TestPruneEmptyDirs(t *testing.T) {
	root := t.TempDir()
	empty := filepath.Join(root, "a", "b", "c")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(empty, stale, stale); err != nil {
		t.Fatal(err)
	}
	occupied := filepath.Join(root, "keep", "content")
	if err := os.MkdirAll(filepath.Dir(occupied), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(occupied, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	pruneEmptyDirs(root, time.Now().Add(-24*time.Hour))

	if _, err := os.Stat(empty); !os.IsNotExist(err) {
		t.Errorf("stale empty tree should be pruned: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "keep")); err != nil {
		t.Errorf("parent of kept content should remain: %v", err)
	}
	if _, err := os.Stat(root); err != nil {
		t.Errorf("root should never be removed: %v", err)
	}
}

package logs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotateIfLarge(t *testing.T) {
	t.Run("no rotation under cap", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "app.log")
		if err := os.WriteFile(path, []byte("small"), 0o644); err != nil {
			t.Fatal(err)
		}

		RotateIfLarge(path, 1024)

		if _, err := os.Stat(path); err != nil {
			t.Fatalf("original file should stay in place: %v", err)
		}
		if _, err := os.Stat(path + ".1"); !os.IsNotExist(err) {
			t.Fatalf("no .1 copy expected under cap, got: %v", err)
		}
	})

	t.Run("rotates over cap", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "app.log")
		old := strings.Repeat("x", 2048)
		if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
			t.Fatal(err)
		}

		RotateIfLarge(path, 1024)

		rotated, err := os.ReadFile(path + ".1")
		if err != nil {
			t.Fatalf("rotated copy should exist: %v", err)
		}
		if string(rotated) != old {
			t.Error("rotated copy should hold the previous content")
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("original path should be free for the next writer: %v", err)
		}
	})

	t.Run("replaces previous .1", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "app.log")
		if err := os.WriteFile(path+".1", []byte("ancient"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(strings.Repeat("y", 4096)), 0o644); err != nil {
			t.Fatal(err)
		}

		RotateIfLarge(path, 1024)

		rotated, err := os.ReadFile(path + ".1")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(rotated), "ancient") {
			t.Error("stale .1 should be replaced by the newest rotation")
		}
	})

	t.Run("missing file is a no-op", func(t *testing.T) {
		RotateIfLarge(filepath.Join(t.TempDir(), "absent.log"), 1024)
	})

	t.Run("non-positive cap is a no-op", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "app.log")
		if err := os.WriteFile(path, []byte("big file"), 0o644); err != nil {
			t.Fatal(err)
		}

		RotateIfLarge(path, 0)

		if _, err := os.Stat(path); err != nil {
			t.Fatalf("file should be untouched: %v", err)
		}
	})
}

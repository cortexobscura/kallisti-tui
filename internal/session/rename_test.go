//go:build linux || darwin

package session

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRenameExclusive(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if err := root.WriteFile("stage", []byte("verified"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("claimed", []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := root.Symlink("missing", "link"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"claimed", "link"} {
		if err := renameExclusive(root, "stage", name); !errors.Is(err, os.ErrExist) {
			t.Fatalf("expected collision for %s, got %v", name, err)
		}
	}
	if data, err := root.ReadFile("claimed"); err != nil || string(data) != "original" {
		t.Fatal("existing file changed")
	}
	if target, err := root.Readlink("link"); err != nil || target != "missing" {
		t.Fatal("symlink changed")
	}
	if err := os.Rename(dir, filepath.Join(t.TempDir(), "moved")); err != nil {
		t.Fatal(err)
	}
	if err := renameExclusive(root, "stage", "saved"); err != nil {
		t.Fatal(err)
	}
	if data, err := root.ReadFile("saved"); err != nil || string(data) != "verified" {
		t.Fatal("wrong saved contents")
	}
	if _, err := root.Lstat("stage"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("temporary file left behind")
	}
}

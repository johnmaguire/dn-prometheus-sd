package filesd

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestWriteFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "node.json")

	changed, err := WriteFile(path, []byte("[]\n"))
	if err != nil || !changed {
		t.Fatalf("first write: changed=%v err=%v", changed, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o644 {
		t.Errorf("perm = %o, want 644", perm)
	}
	mtime := info.ModTime()

	// Identical content: no write, no mtime churn.
	changed, err = WriteFile(path, []byte("[]\n"))
	if err != nil || changed {
		t.Fatalf("unchanged write: changed=%v err=%v", changed, err)
	}
	info, _ = os.Stat(path)
	if !info.ModTime().Equal(mtime) {
		t.Error("mtime changed on identical content")
	}

	// New content replaces the file.
	changed, err = WriteFile(path, []byte("[1]\n"))
	if err != nil || !changed {
		t.Fatalf("second write: changed=%v err=%v", changed, err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "[1]\n" {
		t.Errorf("content = %q", got)
	}

	// No temp files left behind.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.Contains(e.Name(), ".tmp") {
			t.Errorf("leftover temp file %s", e.Name())
		}
	}
}

func TestCleanupStale(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"node.json", "stale.json", "notes.txt", ".hidden.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "sub.json"), 0o755); err != nil {
		t.Fatal(err)
	}

	removed, err := CleanupStale(dir, map[string]bool{"node": true})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(removed, []string{"stale.json"}) {
		t.Errorf("removed = %v, want [stale.json]", removed)
	}
	for _, name := range []string{"node.json", "notes.txt", ".hidden.json", "sub.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s should have been kept: %v", name, err)
		}
	}
}

func TestDiff(t *testing.T) {
	if d := Diff([]byte("a\nb\n"), []byte("a\nb\n")); d != "" {
		t.Errorf("identical inputs produced diff %q", d)
	}
	d := Diff([]byte("a\nb\nc\n"), []byte("a\nx\nc\n"))
	want := "  a\n- b\n+ x\n  c\n"
	if d != want {
		t.Errorf("Diff = %q, want %q", d, want)
	}
	if d := Diff(nil, []byte("a\n")); d != "+ a\n" {
		t.Errorf("Diff from empty = %q", d)
	}
}

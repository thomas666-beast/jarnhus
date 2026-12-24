package jail

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveInRoot(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	got, err := resolveInRoot(root, "/usr/local/etc/app.conf")
	if err != nil || got != filepath.Join(realRoot, "usr/local/etc/app.conf") {
		t.Fatalf("got %q %v", got, err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "evil")); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveInRoot(root, "/evil/x"); err == nil {
		t.Fatal("a symlink leaving the root must be refused")
	}
}

func TestHashFile(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	os.WriteFile(a, []byte("hello"), 0o644)
	os.WriteFile(b, []byte("hello"), 0o600)
	ha, err1 := hashFile(a)
	hb, err2 := hashFile(b)
	if err1 != nil || err2 != nil || ha != hb {
		t.Fatalf("hashes differ: %v %v %v %v", ha, hb, err1, err2)
	}
}

package vault

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteCachedTokenTightensPermissions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := filepath.Join(home, ".vault-token")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeCachedToken("new"); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := fi.Mode().Perm(); mode != 0o600 {
		t.Fatalf("~/.vault-token mode = %o, want 600", mode)
	}
	if b, _ := os.ReadFile(path); string(b) != "new" {
		t.Fatalf("token not written: %q", b)
	}
}

package profiles

import (
	"os"
	"runtime"
	"testing"
)

func TestMetadata(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("AppData", dir)
	store, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	if other, err := Open(); err == nil {
		other.Close()
		t.Fatal("concurrent writer allowed")
	}
	if err = store.Add("work", "https://example.org/"); err != nil {
		t.Fatal(err)
	}
	info, err := store.root.Stat(filename)
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		t.Fatal("permissions")
	}
	if store.Entries()["work"].Origin != "https://example.org" {
		t.Fatal("uncanonical origin")
	}
	if err = store.root.WriteFile(filename, []byte(`{"work":{"origin":"http://bad.example"}}`), os.FileMode(0600)); err != nil {
		t.Fatal(err)
	}
	store.Close()
	if broken, err := Open(); err == nil {
		broken.Close()
		t.Fatal("accepted non-https metadata")
	}
}

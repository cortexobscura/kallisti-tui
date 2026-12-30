//go:build !js

package session

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUploadLimitIsReadable(t *testing.T) {
	c := &Chat{Initial: Event{UploadMax: 1536}}
	name := filepath.Join(t.TempDir(), "large")
	if err := os.WriteFile(name, make([]byte, 2048), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Upload(t.Context(), "token", name); err == nil || err.Error() != "upload limit is 1.5 KB" {
		t.Fatal(err)
	}
}

package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBlurThumbnails(t *testing.T) {
	name := filepath.Join(t.TempDir(), "config.json")
	check := func(what string, want bool) {
		t.Helper()
		c, err := Load(name)
		if err != nil || c.BlurThumbnails != want {
			t.Errorf("%s: blur %v, err %v", what, c.BlurThumbnails, err)
		}
	}
	check("no file", true)
	os.WriteFile(name, []byte(`{"folders": ["/comics"]}`), 0o600)
	check("not set", true)
	os.WriteFile(name, []byte(`{"folders": ["/comics"], "blur_thumbnails": false}`), 0o600)
	check("off", false)
}

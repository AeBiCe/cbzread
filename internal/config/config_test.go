package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettings(t *testing.T) {
	name := filepath.Join(t.TempDir(), "config.json")
	if c, _, err := Load(name); err != nil || c.BlurThumbnails != nil {
		t.Errorf("no file: %+v, %v", c, err)
	}
	t.Setenv("HOME", "/home/me")
	for text, wrong := range map[string]string{
		`{"folders": ["/comics", "~/x"], "blur_thumbnails": false}`:                                                  "",
		`{"reading_mode": "webtoon", "fit": "width", "cover_size": 2, "sharp_on_hover": true, "start_tab": "local"}`: "",
		`{"keys": {"next_issue": ["x", "g n"]}, "pins": [{"server": "K", "title": "T", "page": "/x"}]}`:              "",
		`{"theme": "~/night.yaml"}`:               "",
		`{"theme": "tinty"}`:                      "",
		`{"theme": "base24-dracula"}`:             "",
		`{"theme": "dracula"}`:                    `"base16-nord"`,
		`{"folders": ["x"]}`:                      "must start",
		`{"reading_mode": "both"}`:                "webtoon",
		`{"cover_size": 9}`:                       "cover_size",
		`{"keys": {"jump": ["x"]}}`:               "jump",
		`{"keys": {"fit": ["x"], "bars": ["x"]}}`: "both",
		`{"pins": [{"server": "K"}]}`:             "pins",
		`{"foldres": []}`:                         "foldres",
	} {
		os.WriteFile(name, []byte(text), 0o600)
		c, _, err := Load(name)
		if (wrong == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), wrong)) {
			t.Errorf("%s: %v", text, err)
		}
		if strings.Contains(text, "night") && c.Theme != "/home/me/night.yaml" {
			t.Errorf("theme %s", c.Theme)
		}
	}
}

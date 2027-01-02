package theme

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	if _, err := Load(filepath.Join(dir, "none.yaml")); err == nil {
		t.Error("loaded nothing")
	}
	if _, err := Load(dir); err == nil {
		t.Error("loaded a folder")
	}
	path := filepath.Join(dir, "mine.yaml")
	os.WriteFile(path, []byte("name: x"), 0o600)
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("without colors: %v", err)
	}
	var colors strings.Builder
	for _, line := range strings.Split(scheme("", "112233"), "\n") {
		if !strings.Contains(line, "name:") && !strings.Contains(line, "scheme:") {
			colors.WriteString(line + "\n")
		}
	}
	os.WriteFile(path, []byte(colors.String()), 0o600)
	if p, err := Load(path); err != nil || p.Name != "mine" {
		t.Errorf("without a name: %q, %v", p.Name, err)
	}
	if p, err := Parse([]byte(scheme(strings.Repeat("ü", 90), "112233"))); err != nil || len([]rune(p.Name)) != 60 {
		t.Errorf("a long name: %q, %v", p.Name, err)
	}
}

func TestTintyNames(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	tinty := FindTinty()
	if want := filepath.Join(home, ".local/share/tinted-theming/tinty"); string(tinty) != want {
		t.Errorf("found %s", tinty)
	}
	for _, f := range []string{"repos/schemes/base16/nord.yaml", "custom-schemes/base16/nord.yml", "custom-schemes/base24/mine.yaml", "custom-schemes/base16/not a name.yaml"} {
		path := filepath.Join(string(tinty), f)
		os.MkdirAll(filepath.Dir(path), 0o700)
		os.WriteFile(path, nil, 0o600)
	}
	if got := tinty.Names(); !slices.Equal(got, []string{"base16-nord", "base24-mine"}) {
		t.Errorf("%q", got)
	}
}

func TestWatch(t *testing.T) {
	dir := t.TempDir()
	if err := Watch(func() {}, filepath.Join(dir, "none")); !os.IsNotExist(err) {
		t.Errorf("a folder that is not there: %v", err)
	}
	changed := make(chan bool, 8)
	go Watch(func() { changed <- true }, filepath.Join(dir, "none"), dir)
	for i := 0; ; i++ { // It may not watch yet.
		os.WriteFile(filepath.Join(dir, "current_scheme"), []byte("x"), 0o600)
		select {
		case <-changed:
			return
		case <-time.After(300 * time.Millisecond):
		}
		if i > 20 {
			t.Fatal("it noticed nothing")
		}
	}
}

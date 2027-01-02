package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPath(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/config")
	if p, err := Path(); err != nil || p != "/config/cbzread/config.json" || AddedPath(p) != "/config/cbzread/added.json" {
		t.Errorf("%s, %v", p, err)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	if p, err := Path(); err == nil {
		t.Errorf("without a home it is %s", p)
	}
}

func TestMistakes(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	dir := t.TempDir()
	if _, _, err := Load(dir); err == nil {
		t.Error("read a folder")
	}
	name := filepath.Join(dir, "config.json")
	for text, want := range map[string]string{
		`{"servers": [{"name": "A", "url": "https://a/"}, {"name": "A", "url": "https://b/"}]}`: "two servers",
		`{"downloads": "here"}`:                        `"downloads"`,
		`{"pins": [{"title": "x", "folder": "here"}]}`: "pinned folder",
		"{\n\"folders\": 3}":                           "line 2",
		`{"text_size": 9999}`:                          "text_size",
	} {
		os.WriteFile(name, []byte(text), 0o600)
		if _, _, err := Load(name); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", text, err)
		}
	}
	os.WriteFile(name, []byte(`{"pins": [{"title": "x", "folder": "~/b"}, {"title": "y", "server": "s", "page": "/p"}]}`), 0o600)
	if c, _, err := Load(name); err != nil || c.Pins[0].Folder != "/home/me/b" {
		t.Errorf("%+v, %v", c.Pins, err)
	}
}

// What is in the file already must not get lost.
func TestChangeFails(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "added.json")
	nothing := func(*Added) error { return nil }
	os.WriteFile(name, []byte("damaged"), 0o600)
	if ChangeAdded(name, nothing) == nil {
		t.Error("changed a damaged file")
	}
	os.WriteFile(name, []byte(`{"servers": [{"name": "A", "url": "https://a/"}]}`), 0o600)
	os.Chmod(name, 0o644)
	if ChangeAdded(name, nothing) == nil {
		t.Error("lost a server that others can read")
	}
	os.Remove(name)
	no := errors.New("no")
	if err := ChangeAdded(name, func(*Added) error { return no }); err != no {
		t.Error(err)
	}
	if _, err := os.Stat(name); err == nil {
		t.Error("made the file although nothing changed")
	}
	file := filepath.Join(dir, "file")
	os.WriteFile(file, nil, 0o600)
	if ChangeAdded(filepath.Join(file, "added.json"), nothing) == nil {
		t.Error("saved in a file as if it were a folder")
	}
	if os.Getuid() == 0 {
		return
	}
	closed := filepath.Join(dir, "closed")
	os.Mkdir(closed, 0o500)
	if ChangeAdded(filepath.Join(closed, "added.json"), nothing) == nil {
		t.Error("saved in a folder that is read-only")
	}
	os.Chmod(closed, 0)
	if ChangeAdded(filepath.Join(closed, "added.json"), nothing) == nil {
		t.Error("saved in a folder that cannot be opened")
	}
	os.Chmod(closed, 0o700)
}

package progress

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultPath(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/state")
	if p, err := DefaultPath(); err != nil || p != "/state/cbzread/progress.json" {
		t.Errorf("%s, %v", p, err)
	}
	t.Setenv("XDG_STATE_HOME", "relative") // Such a value does not count.
	t.Setenv("HOME", "/home/me")
	if p, err := DefaultPath(); err != nil || p != "/home/me/.local/state/cbzread/progress.json" {
		t.Errorf("%s, %v", p, err)
	}
	t.Setenv("HOME", "")
	if p, err := DefaultPath(); err == nil {
		t.Errorf("without a home it is %s", p)
	}
}

// Whatever goes wrong with the file, the program goes on with what it knows.
func TestFileFails(t *testing.T) {
	dir := t.TempDir()
	null := filepath.Join(dir, "null.json")
	os.WriteFile(null, []byte("null"), 0o600)
	s, err := Open(null)
	if err != nil || s.Set("a", 3) != nil {
		t.Errorf("an empty file: %v", err)
	}
	if err := s.Set("a", 3); err != nil {
		t.Error(err)
	}
	if _, err := Open(dir); err == nil {
		t.Error("read a folder")
	}
	os.WriteFile(null, []byte(`{"a": "three"}`), 0o600)
	if _, err := Open(null); err == nil {
		t.Error("a page that is no number")
	}

	// The file gets damaged while the program runs: it is not overwritten.
	path := filepath.Join(dir, "state", "progress.json")
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	if err := s.Set("a", 1); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(path, []byte("damaged"), 0o600)
	if err := s.Set("a", 2); err == nil {
		t.Error("no error")
	}
	if data, _ := os.ReadFile(path); string(data) != "damaged" {
		t.Errorf("overwritten with %s", data)
	}
	if page, ok := s.Page("a"); !ok || page != 2 {
		t.Errorf("page %d, %v", page, ok)
	}

	// The folder cannot be made, or nothing can be written there.
	os.RemoveAll(filepath.Dir(path))
	os.WriteFile(filepath.Dir(path), nil, 0o600)
	if s.Set("a", 4) == nil || writeJSON(path, 1) == nil {
		t.Error("saved in a file as if it were a folder")
	}
	if writeJSON(null, func() {}) == nil {
		t.Error("saved a function")
	}
	if os.Getuid() == 0 {
		return // For root there are no such limits.
	}
	closed := filepath.Join(dir, "closed")
	os.Mkdir(closed, 0o500)
	if writeJSON(filepath.Join(closed, "x.json"), 1) == nil {
		t.Error("saved in a folder that is read-only")
	}
	s = &Store{path: filepath.Join(closed, "x.json"), records: map[string]Record{}}
	os.Chmod(closed, 0)
	if s.Set("a", 1) == nil {
		t.Error("saved in a folder that cannot be opened")
	}
	os.Chmod(closed, 0o700)
}

func TestOldWebtoon(t *testing.T) {
	path := filepath.Join(t.TempDir(), "progress.json")
	os.WriteFile(filepath.Join(filepath.Dir(path), "view.json"), []byte(`{"webtoon": true}`), 0o600)
	if v := readView(path); v.ReadingMode != "webtoon" {
		t.Errorf("%+v", v)
	}
}

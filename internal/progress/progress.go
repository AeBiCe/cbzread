// Package progress remembers how far each local comic has been read, and how
// the user likes to view them.
package progress

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Store keeps the last page read, counted from zero, for each comic in a small
// JSON file. An empty path means nothing is remembered.
type Store struct {
	path  string
	pages map[string]int
	view  View
}

// DefaultPath returns where the file lives.
func DefaultPath() (string, error) {
	dir := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(dir) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "cbzread", "progress.json"), nil
}

// Open reads the store. It returns a usable store even if there is an error.
func Open(path string) (*Store, error) {
	s := &Store{path: path, view: readView(path)}
	var err error
	s.pages, err = read(path)
	if err != nil {
		// Do not overwrite a file that could not be understood.
		s.path = ""
	}
	return s, err
}

func read(path string) (map[string]int, error) {
	pages := map[string]int{}
	if path == "" {
		return pages, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return pages, nil
	}
	if err != nil {
		return pages, err
	}
	if err := json.Unmarshal(data, &pages); err != nil {
		return map[string]int{}, err
	}
	if pages == nil { // The file held "null".
		pages = map[string]int{}
	}
	return pages, nil
}

// Page returns the last page read of a comic, if it was ever opened.
func (s *Store) Page(comic string) (int, bool) {
	n, ok := s.pages[comic]
	return max(n, 0), ok
}

// Set records the last page read and saves it.
func (s *Store) Set(comic string, page int) error {
	if old, ok := s.pages[comic]; ok && old == page {
		return nil
	}
	s.pages[comic] = page
	if s.path == "" {
		return nil
	}
	// Another window may have saved since, so change only this comic.
	pages, err := read(s.path)
	if err != nil {
		return err
	}
	pages[comic] = page
	return writeJSON(s.path, pages)
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// Replace the file in one step, so a crash cannot leave half of it.
	f, err := os.CreateTemp(dir, "new-*") // Only the user can read it.
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// Package progress remembers how far each local comic has been read, and how
// the user likes to view them.
package progress

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Record is what is known about a comic that was opened before.
type Record struct {
	Page int       `json:"page"` // the last one read, counted from zero
	Read time.Time `json:"read,omitzero"`
}

// UnmarshalJSON also takes a plain page number, as older versions wrote.
func (r *Record) UnmarshalJSON(data []byte) error {
	*r = Record{}
	if json.Unmarshal(data, &r.Page) != nil {
		type plain Record
		if err := json.Unmarshal(data, (*plain)(r)); err != nil {
			return err
		}
	}
	r.Page = max(r.Page, 0)
	return nil
}

// Store keeps a record for each comic, by its ID, in a small JSON file. An
// empty path means nothing is remembered.
type Store struct {
	path    string
	records map[string]Record
	view    View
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
	s.records, err = read(path)
	if err != nil {
		// Do not overwrite a file that could not be understood.
		s.path = ""
	}
	return s, err
}

func read(path string) (map[string]Record, error) {
	records := map[string]Record{}
	if path == "" {
		return records, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return records, nil
	}
	if err != nil {
		return records, err
	}
	if err := json.Unmarshal(data, &records); err != nil {
		return map[string]Record{}, err
	}
	if records == nil { // The file held "null".
		records = map[string]Record{}
	}
	return records, nil
}

// Get returns what is known about a comic, if it was ever opened.
func (s *Store) Get(comic string) (Record, bool) {
	r, ok := s.records[comic]
	return r, ok
}

// Page returns the last page read of a comic, if it was ever opened.
func (s *Store) Page(comic string) (int, bool) {
	r, ok := s.records[comic]
	return r.Page, ok
}

// Set records the last page read and saves it.
func (s *Store) Set(comic string, page int) error {
	if old, ok := s.records[comic]; ok && old.Page == page {
		return nil
	}
	r := Record{page, time.Now().UTC().Truncate(time.Second)}
	return s.change(func(records map[string]Record) { records[comic] = r })
}

// Clear forgets comics, so that they count as unread.
func (s *Store) Clear(comics ...string) error {
	return s.change(func(records map[string]Record) {
		for _, c := range comics {
			delete(records, c)
		}
	})
}

// Finish records that the last page of each comic was read. The map has the
// number of that page. Comics that were finished before keep their time.
func (s *Store) Finish(last map[string]int) error {
	now := time.Now().UTC().Truncate(time.Second)
	return s.change(func(records map[string]Record) {
		for c, page := range last {
			if old, ok := records[c]; !ok || old.Page != page {
				records[c] = Record{page, now}
			}
		}
	})
}

// Snapshot returns what is known about comics, to pass to Restore. Those that
// were never opened have nil.
func (s *Store) Snapshot(comics ...string) map[string]*Record {
	all := map[string]*Record{}
	for _, c := range comics {
		all[c] = nil
		if r, ok := s.records[c]; ok {
			all[c] = &r
		}
	}
	return all
}

// Restore puts comics back to how they were.
func (s *Store) Restore(before map[string]*Record) error {
	return s.change(func(records map[string]Record) {
		for c, r := range before {
			if r == nil {
				delete(records, c)
			} else {
				records[c] = *r
			}
		}
	})
}

// Rename moves records to other IDs, from the keys of ids to its values. A
// record that is there already is not replaced.
func (s *Store) Rename(ids map[string]string) error {
	return s.change(func(records map[string]Record) {
		for from, to := range ids {
			r, ok := records[from]
			if !ok {
				continue
			}
			if _, taken := records[to]; !taken {
				records[to] = r
			}
			delete(records, from)
		}
	})
}

// change applies f to the records in memory and to those in the file. Another
// window may have saved others there since.
func (s *Store) change(f func(map[string]Record)) error {
	f(s.records)
	if s.path == "" {
		return nil
	}
	return s.locked(func() error {
		old, err := read(s.path)
		if err != nil {
			return err
		}
		records := maps.Clone(old)
		f(records)
		if maps.Equal(records, old) {
			return nil
		}
		return writeJSON(s.path, records)
	})
}

// locked runs f while no other window changes anything.
func (s *Store) locked(f func() error) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// Closing the folder ends the lock.
	lock, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	return f()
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

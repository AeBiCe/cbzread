package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"syscall"
)

// Added is what the user added in the program. It is kept apart from the config
// file, which cbzread never writes to. Like that one, it may hold the addresses
// of servers, which are secrets, so only the process that reads the settings may
// touch it.
type Added struct {
	Folders []string `json:"folders,omitempty"`
	Servers []Server `json:"servers,omitempty"`
	// Downloads is the folder that they picked for comics from servers.
	Downloads string `json:"downloads,omitempty"`
}

// AddedPath returns where the file lives, given that of the config file.
func AddedPath(config string) string { return filepath.Join(filepath.Dir(config), "added.json") }

// LoadAdded reads the file. Like Load, it leaves out servers that it must not
// use, and says so.
func LoadAdded(name string) (Added, []string, error) {
	c, wrong, err := Load(name)
	return Added{c.Folders, c.Servers, c.Downloads}, wrong, err
}

// ChangeAdded applies f to the file. Nothing is changed if f returns an error.
func ChangeAdded(name string, f func(*Added) error) error {
	dir := filepath.Dir(name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// Another window may be doing the same. Closing the folder ends the lock.
	lock, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	a, wrong, err := LoadAdded(name)
	if err != nil {
		return err
	}
	if len(wrong) > 0 {
		return errors.New(wrong[0]) // Saving would lose what was left out.
	}
	if err := f(&a); err != nil {
		return err
	}
	data, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	// Replace the file in one step, so a crash cannot leave half of it. Only the
	// user can read what CreateTemp makes.
	t, err := os.CreateTemp(dir, "new-*")
	if err != nil {
		return err
	}
	defer os.Remove(t.Name())
	_, err = t.Write(append(data, '\n'))
	if err := errors.Join(err, t.Sync(), t.Close()); err != nil {
		return err
	}
	return os.Rename(t.Name(), name)
}

// AddFolder adds a folder unless it is there already.
func (a *Added) AddFolder(path string) {
	if !slices.Contains(a.Folders, path) {
		a.Folders = append(a.Folders, path)
	}
}

// PutServer adds a server, or replaces the one called old.
func (a *Added) PutServer(old string, s Server) error {
	at := slices.IndexFunc(a.Servers, func(o Server) bool { return o.Name == old })
	if slices.ContainsFunc(a.Servers, func(o Server) bool { return o.Name == s.Name && o.Name != old }) {
		return fmt.Errorf("there is already a server called %q", s.Name)
	}
	if at < 0 {
		a.Servers = append(a.Servers, s)
	} else {
		a.Servers[at] = s
	}
	return nil
}

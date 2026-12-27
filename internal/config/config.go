// Package config loads the user's settings.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"cbzread/internal/settings"
	"cbzread/internal/theme"
)

type Config struct {
	// Folders are searched for CBZ files. A leading "~/" means the home folder.
	Folders []string `json:"folders"`
	Servers []Server `json:"servers"`
	// What is set here is what the program starts with, whatever the user chose
	// in the program before.
	settings.Settings
}

// Path returns where the config file lives.
func Path() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "cbzread", "config.json"), nil
}

// Load reads the config file. A missing file is not an error.
func Load(name string) (Config, error) {
	var c Config
	data, err := os.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields() // Report typos instead of ignoring them.
	if err := dec.Decode(&c); err != nil {
		return c, fmt.Errorf("%s: %w", name, err)
	}
	if err := c.Check(); err != nil {
		return c, fmt.Errorf("%s: %w", name, err)
	}
	st, err := os.Stat(name)
	if err != nil {
		return c, err
	}
	for _, s := range c.Servers {
		if err := s.check(st.Mode()); err != nil {
			return c, fmt.Errorf("%s: %w", name, err)
		}
	}
	for i, f := range c.Folders {
		if c.Folders[i], err = full(f); err != nil {
			return c, fmt.Errorf("%s: folder %w", name, err)
		}
	}
	switch t := c.Theme; {
	case t == "" || slices.Contains([]string{"default", "light", "tinty"}, t) || theme.IsScheme(t):
	default:
		if c.Theme, err = full(t); err != nil {
			return c, fmt.Errorf(`%s: "theme" %w, or be "default", "light", "tinty" or the name of a scheme such as "base16-nord"`, name, err)
		}
	}
	return c, nil
}

// full returns the whole path of a file.
func full(path string) (string, error) {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		return filepath.Join(home, rest), err
	}
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("%q must start with / or ~/", path)
	}
	return path, nil
}

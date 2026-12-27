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
	"strings"
)

type Config struct {
	// Folders are searched for CBZ files. A leading "~/" means the home folder.
	Folders []string `json:"folders"`
	Servers []Server `json:"servers"`
	// BlurThumbnails hides what happens on the unread pages shown on a comic's own
	// page. It is on unless turned off.
	BlurThumbnails bool `json:"blur_thumbnails"`
	// SharpOnHover shows a blurred thumbnail sharp under the mouse pointer.
	SharpOnHover bool `json:"sharp_on_hover"`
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
	c := Config{BlurThumbnails: true}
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
		if rest, ok := strings.CutPrefix(f, "~/"); ok {
			home, err := os.UserHomeDir()
			if err != nil {
				return c, err
			}
			c.Folders[i] = filepath.Join(home, rest)
		} else if !filepath.IsAbs(f) {
			return c, fmt.Errorf("%s: folder %q must start with / or ~/", name, f)
		}
	}
	return c, nil
}

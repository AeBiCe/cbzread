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
	// Downloads is where comics from servers are saved.
	Downloads string `json:"downloads"`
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

// Load reads the config file. A missing file is not an error. A server whose
// address others could have read is left out, and the texts say so.
func Load(name string) (Config, []string, error) {
	c, wrong, err := load(name)
	if err != nil {
		return Config{}, nil, err
	}
	return c, wrong, nil
}

func load(name string) (c Config, wrong []string, err error) {
	data, err := os.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil, nil
	}
	if err != nil {
		return c, nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields() // Report typos instead of ignoring them.
	if err := dec.Decode(&c); err != nil {
		return c, nil, explain(data, err)
	}
	if err := c.Check(); err != nil {
		return c, nil, err
	}
	st, err := os.Stat(name)
	if err != nil {
		return c, nil, err
	}
	names := map[string]bool{}
	for _, s := range c.Servers {
		if err := s.Check(); err != nil {
			return c, nil, err
		}
		if names[s.Name] {
			return c, nil, fmt.Errorf("there are two servers called %q", s.Name)
		}
		names[s.Name] = true
	}
	c.Servers = slices.DeleteFunc(c.Servers, func(s Server) bool {
		exposed := s.URL != "" && st.Mode().Perm()&0o077 != 0
		if exposed {
			wrong = append(wrong, fmt.Sprintf(`The server %q is not used, because others can read its address in %s. Run chmod 600 on that file, or use "url_command".`, s.Name, name))
		}
		return exposed
	})
	for i, f := range c.Folders {
		if c.Folders[i], err = full(f); err != nil {
			return c, nil, fmt.Errorf("folder %w", err)
		}
	}
	if c.Downloads != "" {
		if c.Downloads, err = full(c.Downloads); err != nil {
			return c, nil, fmt.Errorf(`"downloads" %w`, err)
		}
	}
	for i, p := range c.Pins {
		if p.Folder == "" {
			continue
		}
		if c.Pins[i].Folder, err = full(p.Folder); err != nil {
			return c, nil, fmt.Errorf("pinned folder %w", err)
		}
	}
	switch t := c.Theme; {
	case t == "" || slices.Contains([]string{"default", "light", "tinty"}, t) || theme.IsScheme(t):
	default:
		if c.Theme, err = full(t); err != nil {
			return c, nil, fmt.Errorf(`"theme" %w, or be "default", "light", "tinty" or the name of a scheme such as "base16-nord"`, err)
		}
	}
	return c, wrong, nil
}

// explain adds the line to an error of the JSON decoder.
func explain(data []byte, err error) error {
	at := int64(-1)
	if e := (*json.SyntaxError)(nil); errors.As(err, &e) {
		at = e.Offset
	}
	if e := (*json.UnmarshalTypeError)(nil); errors.As(err, &e) {
		at = e.Offset
		err = fmt.Errorf("%q cannot be a %s", e.Field, e.Value)
	}
	if at < 0 || at > int64(len(data)) {
		return errors.New(strings.TrimPrefix(err.Error(), "json: "))
	}
	return fmt.Errorf("line %d: %w", bytes.Count(data[:at], []byte("\n"))+1, err)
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

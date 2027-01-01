// Package theme reads color schemes in the format of Tinted Theming: base16 and
// base24.
package theme

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const maxBytes = 64 << 10 // of a scheme; most have less than one

// Palette is a color scheme.
type Palette struct {
	Name   string
	Colors [16][3]uint8 // base00 to base0F
}

// Schemes are YAML, but only ever use this much of it. Older ones have the
// colors at the top, without "palette" and often without the "#".
var (
	colorLine = regexp.MustCompile(`(?m)^\s*["']?base0([0-9A-Fa-f])["']?\s*:\s*["']?#?([0-9A-Fa-f]{6})["']?\s*(?:#.*)?$`)
	nameLine  = regexp.MustCompile(`(?m)^(?:name|scheme)\s*:\s*(.*?)\s*$`)
)

// Parse reads a scheme.
func Parse(data []byte) (Palette, error) {
	var p Palette
	seen := 0
	for _, m := range colorLine.FindAllSubmatch(data, -1) {
		i, _ := strconv.ParseUint(string(m[1]), 16, 8)
		c, _ := strconv.ParseUint(string(m[2]), 16, 32)
		p.Colors[i] = [3]uint8{uint8(c >> 16), uint8(c >> 8), uint8(c)}
		seen |= 1 << i
	}
	if seen != 1<<16-1 {
		return p, errors.New("this is not a base16 or base24 scheme with all its colors")
	}
	if m := nameLine.FindSubmatch(data); m != nil {
		p.Name = strings.Trim(string(m[1]), `"'`)
		if r := []rune(p.Name); len(r) > 60 {
			p.Name = string(r[:60])
		}
	}
	return p, nil
}

// Load reads the scheme in a file.
func Load(path string) (Palette, error) {
	f, err := os.Open(path)
	if err != nil {
		return Palette{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes))
	if err != nil {
		return Palette{}, err
	}
	p, err := Parse(data)
	if err != nil {
		return p, fmt.Errorf("%s: %w", path, err)
	}
	if p.Name == "" {
		p.Name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	return p, nil
}

// Tinty is the folder where tinty keeps its data.
type Tinty string

// FindTinty returns where that folder is by default.
func FindTinty() Tinty {
	dir := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(dir) {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "share")
	}
	return Tinty(filepath.Join(dir, "tinted-theming", "tinty"))
}

// Current returns the scheme that tinty applied last.
func (t Tinty) Current() (Palette, error) {
	for _, file := range []string{"artifacts/current_scheme", "current_scheme"} { // The second for older versions.
		data, err := os.ReadFile(filepath.Join(string(t), file))
		if err == nil && strings.TrimSpace(string(data)) != "" {
			return t.Scheme(strings.TrimSpace(string(data)))
		}
	}
	return Palette{}, errors.New("tinty has not applied a scheme yet")
}

var slug = regexp.MustCompile(`^(base16|base24)-([A-Za-z0-9_.-]+)$`)

// IsScheme reports whether name could be one of tinty's schemes.
func IsScheme(name string) bool { return slug.MatchString(name) }

// Names returns the schemes that tinty has.
func (t Tinty) Names() []string {
	var all []string
	for _, folder := range []string{"scheme-repos/*", "repos/schemes", "custom-schemes"} {
		for _, kind := range []string{"base16", "base24"} {
			files, _ := filepath.Glob(filepath.Join(string(t), folder, kind, "*.y*ml"))
			for _, f := range files {
				name := kind + "-" + strings.TrimSuffix(filepath.Base(f), filepath.Ext(f))
				if IsScheme(name) {
					all = append(all, name)
				}
			}
		}
	}
	slices.Sort(all)
	return slices.Compact(all)
}

// Scheme returns one of the schemes that tinty has, such as "base16-ocean".
func (t Tinty) Scheme(name string) (Palette, error) {
	m := slug.FindStringSubmatch(name)
	if m == nil {
		return Palette{}, fmt.Errorf("%q is not the name of a scheme", name)
	}
	extra, _ := filepath.Glob(filepath.Join(string(t), "scheme-repos", "*"))
	for _, dir := range append([]string{filepath.Join(string(t), "scheme-repos", "schemes"), filepath.Join(string(t), "repos", "schemes"), filepath.Join(string(t), "custom-schemes")}, extra...) {
		for _, ext := range []string{".yaml", ".yml"} {
			p, err := Load(filepath.Join(dir, m[1], m[2]+ext))
			if err == nil || !errors.Is(err, os.ErrNotExist) {
				return p, err
			}
		}
	}
	return Palette{}, fmt.Errorf("tinty has no scheme %q", name)
}

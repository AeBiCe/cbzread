package progress

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"

	"cbzread/internal/settings"
	"cbzread/internal/theme"
)

// SeriesView is how the user wants to read one series, where that differs from the
// settings.
type SeriesView struct {
	// Series is a name for the series that has no secret in it.
	Series      string `json:"series"`
	ReadingMode string `json:"reading_mode,omitempty"`
	Fit         string `json:"fit,omitempty"`
	Shifted     bool   `json:"shifted,omitempty"` // pairs of pages start with the cover
}

// View is what the user has chosen in the program, and how it was left.
type View struct {
	settings.Settings
	// Tab is the last one used, by its ID.
	Tab string `json:"tab,omitempty"`
	// Dismissed has the problems that the user does not want to see again.
	Dismissed []string `json:"dismissed,omitempty"`
	// Scheme has the colors of the theme, if that was chosen from those of tinty or
	// from a file.
	Scheme *theme.Palette `json:"scheme,omitempty"`
	// Explained has the things that the user was told once.
	Explained []string `json:"explained,omitempty"`
	// Downloaded has the comics from servers that were downloaded, the last one last.
	Downloaded []Downloaded `json:"downloaded,omitempty"`
	// Series has those with settings of their own, the one used last first.
	Series []SeriesView `json:"series,omitempty"`
}

// Downloaded says which local comic is a copy of one on a server.
type Downloaded struct {
	Comic string `json:"comic"` // the ID of the one on the server
	File  string `json:"file"`  // the fingerprint of the copy
}

func viewPath(path string) string {
	return filepath.Join(filepath.Dir(path), "view.json")
}

// readView returns the default view if there is none that can be read. Unlike
// progress, it is not worth bothering the user about.
func readView(path string) View {
	if path == "" {
		return View{}
	}
	data, err := os.ReadFile(viewPath(path))
	if err != nil {
		return View{}
	}
	var v struct {
		View
		// Older versions had these in place of a reading mode.
		Webtoon  bool `json:"webtoon"`
		TwoPages bool `json:"two_pages"`
	}
	if json.Unmarshal(data, &v) != nil || v.Check() != nil {
		return View{}
	}
	switch {
	case v.ReadingMode != "":
	case v.Webtoon:
		v.ReadingMode = "webtoon"
	case v.TwoPages:
		v.ReadingMode = "two-pages"
	}
	return v.View
}

// View returns the view last set, also by an earlier run. What it refers to
// must not be changed.
func (s *Store) View() View { return s.view }

// ChangeView applies f to the view and saves it. Other windows may have saved
// other changes since, so f is applied to the saved view as well. It must
// replace what it refers to rather than change that.
func (s *Store) ChangeView(f func(*View)) error {
	old := s.view
	f(&s.view)
	if s.path == "" || reflect.DeepEqual(old, s.view) {
		return nil
	}
	return s.locked(func() error {
		v := readView(s.path)
		f(&v)
		return writeJSON(viewPath(s.path), v)
	})
}

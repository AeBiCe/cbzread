package progress

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
)

// View is how the user last chose to see things.
type View struct {
	Webtoon bool `json:"webtoon"`
	// Fit is how a page fills the window: "width", "height", or else whole.
	Fit       string `json:"fit,omitempty"`
	CoverSize int    `json:"cover_size"` // steps from the normal size
	// Tab is the last one used, by its ID.
	Tab  string `json:"tab,omitempty"`
	Pins []Pin  `json:"pins,omitempty"`
	// Dismissed has the problems that the user does not want to see again.
	Dismissed []string `json:"dismissed,omitempty"`
}

// Pin is a page of a server that has its own tab.
type Pin struct {
	Server string `json:"server"` // its name in the config file
	Title  string `json:"title"`
	// Page is where it is on the server. It must not contain a key.
	Page string `json:"page"`
}

func viewPath(path string) string {
	return filepath.Join(filepath.Dir(path), "view.json")
}

// readView returns the default view if there is none that can be read. Unlike
// progress, it is not worth bothering the user about.
func readView(path string) View {
	var v View
	if path == "" {
		return v
	}
	data, err := os.ReadFile(viewPath(path))
	if err != nil || json.Unmarshal(data, &v) != nil {
		return View{}
	}
	return v
}

// View returns the view last set, also by an earlier run. Its Pins must not be
// changed in place.
func (s *Store) View() View { return s.view }

// SetView records and saves the view.
func (s *Store) SetView(v View) error {
	if reflect.DeepEqual(v, s.view) {
		return nil
	}
	s.view = v
	if s.path == "" {
		return nil
	}
	return writeJSON(viewPath(s.path), v)
}

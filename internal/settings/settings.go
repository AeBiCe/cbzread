// Package settings has everything that the user can change, either in the
// program or in the config file.
package settings

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"cbzread/internal/keys"
)

// Settings are the user's choices. Whatever is empty was not chosen.
type Settings struct {
	ReadingMode string `json:"reading_mode,omitempty"` // one of Modes
	Fit         string `json:"fit,omitempty"`          // one of Fits
	// BubbleOrder is one of Orders.
	BubbleOrder string `json:"bubble_order,omitempty"`
	CoverSize   *int   `json:"cover_size,omitempty"` // steps from the normal size
	TextSize    *int   `json:"text_size,omitempty"`  // in percent
	Sort        string `json:"sort,omitempty"`       // one of Sorts
	// UnreadOnly leaves out the series that are finished.
	UnreadOnly *bool `json:"unread_only,omitempty"`
	// BlurThumbnails hides what happens on the unread pages shown on a comic's
	// own page. It is on unless turned off.
	BlurThumbnails *bool `json:"blur_thumbnails,omitempty"`
	// SharpOnHover shows a blurred thumbnail sharp under the mouse pointer.
	SharpOnHover *bool `json:"sharp_on_hover,omitempty"`
	// AskDownloads lets the user pick a folder for each download.
	AskDownloads *bool `json:"ask_download_folder,omitempty"`
	// Theme is "default", "light", "tinty", the name of one of tinty's schemes,
	// or the path of a scheme.
	Theme string `json:"theme,omitempty"`
	// RoundedCorners is on unless turned off.
	RoundedCorners *bool `json:"rounded_corners,omitempty"`
	// HiddenTabs are left out at the top: "local", or names of servers or pins.
	HiddenTabs []string      `json:"hidden_tabs,omitempty"`
	Keys       keys.Bindings `json:"keys,omitempty"`
	Pins       []Pin         `json:"pins,omitempty"`
	// StartTab is "local" or the name of a server. Without it, the tab last used
	// is shown.
	StartTab string `json:"start_tab,omitempty"`
}

// Pin is a page of a server, or a folder of the library, that has its own tab.
type Pin struct {
	Folder string `json:"folder,omitempty"` // without the others, apart from the title
	Server string `json:"server,omitempty"` // its name in the config file
	Title  string `json:"title"`
	// Page is where it is on the server. It must not contain a key.
	Page string `json:"page,omitempty"`
}

const MinTextSize, MaxTextSize = 80, 200

const MinCoverSize, MaxCoverSize = -2, 5 // about 100 to 490 dp wide

var (
	Modes = []string{"one-page", "two-pages", "webtoon"}
	Fits  = []string{"page", "width"}
	// Sorts are the orders of the series in the library.
	Sorts = []string{"name", "last-read", "added"}
	// Orders are for speech bubbles. The first asks the comic.
	Orders = []string{"auto", "left-to-right", "right-to-left"}
)

// Check reports mistakes.
func (s Settings) Check() error {
	oneOf := func(name, value string, all []string) error {
		if value == "" || slices.Contains(all, value) {
			return nil
		}
		return fmt.Errorf(`%q must be one of "%s"`, name, strings.Join(all, `", "`))
	}
	if s.Fit == "height" {
		s.Fit = "" // Older versions had it. Now it is the same as "page".
	}
	if err := cmp.Or(oneOf("reading_mode", s.ReadingMode, Modes), oneOf("fit", s.Fit, Fits), oneOf("sort", s.Sort, Sorts), oneOf("bubble_order", s.BubbleOrder, Orders), s.Keys.Check()); err != nil {
		return err
	}
	if n := s.CoverSize; n != nil && (*n < MinCoverSize || *n > MaxCoverSize) {
		return fmt.Errorf(`"cover_size" must be from %d to %d`, MinCoverSize, MaxCoverSize)
	}
	if n := s.TextSize; n != nil && (*n < MinTextSize || *n > MaxTextSize) {
		return fmt.Errorf(`"text_size" must be from %d to %d`, MinTextSize, MaxTextSize)
	}
	for _, p := range s.Pins {
		if p.Title == "" || (p.Server == "") != (p.Page == "") || (p.Server == "") == (p.Folder == "") {
			return errors.New(`each of the "pins" needs a "title", and a "folder" or a "server" and "page"`)
		}
	}
	return nil
}

// Over returns s with whatever it leaves out taken from below. Keys and pins
// are not included, because those are combined.
func (s Settings) Over(below Settings) Settings {
	hidden := s.HiddenTabs
	if hidden == nil {
		hidden = below.HiddenTabs
	}
	return Settings{
		ReadingMode:    cmp.Or(s.ReadingMode, below.ReadingMode),
		Fit:            cmp.Or(s.Fit, below.Fit),
		BubbleOrder:    cmp.Or(s.BubbleOrder, below.BubbleOrder),
		CoverSize:      cmp.Or(s.CoverSize, below.CoverSize),
		TextSize:       cmp.Or(s.TextSize, below.TextSize),
		Sort:           cmp.Or(s.Sort, below.Sort),
		UnreadOnly:     cmp.Or(s.UnreadOnly, below.UnreadOnly),
		StartTab:       cmp.Or(s.StartTab, below.StartTab),
		BlurThumbnails: cmp.Or(s.BlurThumbnails, below.BlurThumbnails),
		SharpOnHover:   cmp.Or(s.SharpOnHover, below.SharpOnHover),
		AskDownloads:   cmp.Or(s.AskDownloads, below.AskDownloads),
		Theme:          cmp.Or(s.Theme, below.Theme),
		RoundedCorners: cmp.Or(s.RoundedCorners, below.RoundedCorners),
		HiddenTabs:     hidden,
	}
}

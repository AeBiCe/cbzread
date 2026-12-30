package comic

import (
	"bytes"
	"encoding/xml"
	"strings"
	"time"
)

// Info is the part of ComicInfo.xml that the reader uses.
type Info struct {
	Title     string
	Series    string
	Number    string
	Summary   string // may have several paragraphs, separated by "\n"
	Publisher string
	Writer    string
	Artist    string
	Genre     string
	Year      string
	Month     string
	// RightToLeft is for manga that is read that way.
	RightToLeft bool
}

func parseInfo(data []byte) (Info, error) {
	var x struct {
		XMLName   xml.Name `xml:"ComicInfo"`
		Title     string
		Series    string
		Number    string
		Summary   string
		Publisher string
		Writer    string
		Penciller string
		Genre     string
		Year      string
		Month     string
		Manga     string
	}
	// encoding/xml never fetches external entities or expands custom ones.
	if err := xml.NewDecoder(bytes.NewReader(data)).Decode(&x); err != nil {
		return Info{}, err
	}
	return Info{
		Title:       Clean(x.Title),
		Series:      Clean(x.Series),
		Number:      Clean(x.Number),
		Summary:     CleanParagraphs(x.Summary),
		Publisher:   Clean(x.Publisher),
		Writer:      Clean(x.Writer),
		Artist:      Clean(x.Penciller),
		Genre:       Clean(x.Genre),
		Year:        cleanDate(x.Year),
		Month:       cleanDate(x.Month),
		RightToLeft: strings.TrimSpace(x.Manga) == "YesAndRightToLeft",
	}, nil
}

// cleanDate drops the values that mean "unknown" in ComicInfo.xml.
func cleanDate(s string) string {
	if s = Clean(s); s == "-1" || s == "0" {
		return ""
	}
	return s
}

// CleanParagraphs is Clean for longer text. It keeps line breaks.
func CleanParagraphs(s string) string {
	var out []string
	for line := range strings.Lines(s) {
		if line = Clean(line); line != "" {
			out = append(out, line)
		}
		if len(out) == 50 {
			break
		}
	}
	return strings.Join(out, "\n")
}

// Name is the comic's display name.
func (i Info) Name() string {
	if i.Series == "" {
		return i.Title
	}
	s := i.Series
	if i.Number != "" {
		s += " #" + i.Number
	}
	if i.Title != "" && i.Title != i.Series {
		s += ": " + i.Title
	}
	return s
}

// IssueName is the display name for places that already show the series.
func (i Info) IssueName() string {
	switch {
	case i.Number == "":
		return i.Name()
	case i.Title == "" || i.Title == i.Series:
		return "#" + i.Number
	}
	return "#" + i.Number + ": " + i.Title
}

// Details describes the comic in a few short lines, leaving out what is not
// known.
func (i Info) Details() []string {
	var lines []string
	if i.Writer != "" {
		lines = append(lines, "Written by "+i.Writer)
	}
	if i.Artist != "" {
		lines = append(lines, "Art by "+i.Artist)
	}
	date := i.Year
	if m, err := time.Parse("1", i.Month); err == nil && date != "" {
		date = m.Month().String() + " " + date
	}
	var rest []string
	for _, s := range []string{i.Publisher, date, i.Genre} {
		if s != "" {
			rest = append(rest, s)
		}
	}
	if len(rest) > 0 {
		lines = append(lines, strings.Join(rest, " · "))
	}
	return lines
}

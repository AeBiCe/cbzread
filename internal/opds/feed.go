package opds

import (
	"bytes"
	"cmp"
	"context"
	"encoding/xml"
	"errors"
	"html"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"cbzread/internal/comic"
)

const (
	maxEntries = 5000 // in one page of a feed
	maxLinks   = 200  // of each kind, that lead from it to others
)

// Feed is a page of the catalog.
type Feed struct {
	Title   string
	Entries []Entry
	Next    string // the address of the next page, if there is one
	Search  string // the address of the search description or template
	Facets  []Link // other selections or orders of the same list
	Lists   []Link // other lists that the server points to, such as what is new
}

// Link leads to another feed.
type Link struct {
	Title   string
	Group   string // what facets that exclude each other have in common
	Address string
	Active  bool // it is the one being shown
	Count   int  // how many there are, or 0 if that is not known
}

// Entry is either a folder, if it has a Feed, or a comic, if it has a Stream.
// With neither, it is something this program cannot read.
type Entry struct {
	Info   comic.Info
	Cover  string
	Thumb  string
	Feed   string
	Stream string // the address of the pages, with marks to fill in
	Pages  int
	// Page is the last page read, counted from zero, or -1.
	Page     int
	Finished bool

	File      File   // the whole comic, if it can be downloaded
	Format    string // of the file, if cbzread cannot read it
	Elsewhere bool   // it has to be bought or borrowed
	Full      string // the address of all that is known about it, if this is not all
}

// IsSeries guesses from the address whether the feed has the issues of one
// series. Kavita and Komga both have series/ and a number or ID there.
func (e Entry) IsSeries() bool {
	u, err := url.Parse(e.Feed)
	return err == nil && path.Base(path.Dir(u.Path)) == "series"
}

// IsUnfinished guesses from the address whether the feed has what the user is
// in the middle of. Kavita calls it on-deck; Komga has that and keep-reading.
func (e Entry) IsUnfinished() bool {
	u, err := url.Parse(e.Feed)
	if err != nil {
		return false
	}
	name := strings.NewReplacer("-", "", "_", "").Replace(strings.ToLower(path.Base(u.Path)))
	return slices.Contains([]string{"ondeck", "keepreading", "continuereading", "currentlyreading", "inprogress"}, name)
}

// These stand for the placeholders of a template while it is handled as a URL,
// where braces are not allowed.
const (
	pageMark  = "cbzreadPageNumber"
	widthMark = "cbzreadMaxWidth"
	termsMark = "cbzreadSearchTerms"
)

var marks = strings.NewReplacer(
	"{pageNumber}", pageMark, "%7BpageNumber%7D", pageMark, "%7bpageNumber%7d", pageMark,
	"{maxWidth}", widthMark, "%7BmaxWidth%7D", widthMark, "%7bmaxWidth%7d", widthMark,
	"{searchTerms}", termsMark, "{searchTerms?}", termsMark,
)

type xmlLink struct {
	Rel      string `xml:"rel,attr"`
	Type     string `xml:"type,attr"`
	Href     string `xml:"href,attr"`
	Count    int    `xml:"http://vaemendis.net/opds-pse/ns count,attr"`
	LastRead *int   `xml:"http://vaemendis.net/opds-pse/ns lastRead,attr"`
	Title    string `xml:"title,attr"`
	Length   int64  `xml:"length,attr"`
	Group    string `xml:"http://opds-spec.org/2010/catalog facetGroup,attr"`
	Active   bool   `xml:"http://opds-spec.org/2010/catalog activeFacet,attr"`
	Entries  int    `xml:"http://purl.org/syndication/thread/1.0 count,attr"`
	Indirect []struct {
		Type string `xml:"type,attr"`
	} `xml:"http://opds-spec.org/2010/catalog indirectAcquisition"`
}

type xmlText struct {
	Type  string `xml:"type,attr"`
	Text  string `xml:",chardata"`
	Inner string `xml:",innerxml"`
}

type xmlEntry struct {
	Title     xmlText   `xml:"title"`
	Summary   xmlText   `xml:"summary"`
	Content   xmlText   `xml:"content"`
	Links     []xmlLink `xml:"link"`
	Authors   []string  `xml:"author>name"`
	Publisher string    `xml:"publisher"`
	Issued    string    `xml:"issued"`
	Category  []struct {
		Label string `xml:"label,attr"`
		Term  string `xml:"term,attr"`
	} `xml:"category"`
}

type xmlFeed struct {
	XMLName xml.Name   `xml:"feed"`
	Title   xmlText    `xml:"title"`
	Links   []xmlLink  `xml:"link"`
	Entries []xmlEntry `xml:"entry"`
}

const (
	relImage  = "http://opds-spec.org/image"
	relThumb  = "http://opds-spec.org/image/thumbnail"
	relStream = "http://vaemendis.net/opds-pse/stream"
	relFacet  = "http://opds-spec.org/facet"
)

// lists are the relations of feeds that stand on their own, and what to call those
// without a title.
var lists = map[string]string{
	"http://opds-spec.org/sort/new": "New", "http://opds-spec.org/sort/popular": "Popular",
	"http://opds-spec.org/featured": "Featured", "http://opds-spec.org/recommended": "Recommended",
	"http://opds-spec.org/shelf": "Your shelf", "http://opds-spec.org/subscriptions": "Your subscriptions",
}

// Root is the address of the first page of the catalog.
func (c *Client) Root() string { return c.root.String() }

// Feed fetches a page of the catalog.
func (c *Client) Feed(ctx context.Context, address string) (*Feed, error) {
	data, base, err := c.document(ctx, address)
	if err != nil {
		return nil, err
	}
	return parseFeed(data, base)
}

func parseFeed(data []byte, base *url.URL) (*Feed, error) {
	var x xmlFeed
	// encoding/xml never fetches external entities or expands custom ones.
	if err := xml.NewDecoder(bytes.NewReader(data)).Decode(&x); err != nil {
		return nil, &Error{msg: "the server did not send an OPDS feed; is the address right, and is there a login page in front of it?"}
	}
	f := &Feed{Title: comic.Clean(x.Title.plain())}
	for _, l := range x.Links {
		switch l.Rel {
		case "next":
			f.Next = resolve(base, l.Href)
		case "search":
			// Prefer a feed, which needs one request less.
			if f.Search == "" || isFeed(l.Type) {
				f.Search = resolve(base, l.Href)
			}
		case relFacet:
			to := Link{Title: comic.Clean(l.Title), Group: comic.Clean(l.Group), Address: resolve(base, l.Href), Active: l.Active, Count: l.Entries}
			if to.Title != "" && to.Address != "" && len(f.Facets) < maxLinks {
				f.Facets = append(f.Facets, to)
			}
		default:
			to := Link{Title: cmp.Or(comic.Clean(l.Title), lists[l.Rel]), Address: resolve(base, l.Href)}
			if lists[l.Rel] != "" && to.Address != "" && len(f.Lists) < maxLinks {
				f.Lists = append(f.Lists, to)
			}
		}
	}
	if len(x.Entries) > maxEntries {
		return nil, &Error{msg: "the server sent too many entries at once"}
	}
	for _, e := range x.Entries {
		f.Entries = append(f.Entries, e.entry(base))
	}
	// Kavita repeats the comic to continue with at the top.
	last := map[string]int{}
	for i, e := range f.Entries {
		if e.Stream != "" {
			last[e.Stream] = i
		}
	}
	i := -1
	f.Entries = slices.DeleteFunc(f.Entries, func(e Entry) bool {
		i++
		return e.Stream != "" && last[e.Stream] != i
	})
	return f, nil
}

func isFeed(mime string) bool { return strings.HasPrefix(mime, "application/atom+xml") }

// resolve returns the full address of a link, or "" if it is invalid or leads
// to another server.
func resolve(base *url.URL, href string) string {
	if href == "" {
		return ""
	}
	// Kavita escapes some of its links twice.
	href = strings.ReplaceAll(href, "&amp;", "&")
	u, err := base.Parse(strings.TrimSpace(marks.Replace(href)))
	if err != nil || !sameOrigin(u, base) {
		return ""
	}
	u.User, u.Fragment = nil, ""
	return u.String()
}

// Kavita's marks for how far a comic has been read, and what it puts in front
// of summaries.
const progressIcons = "⭘◔◑◕⬤"

var fileFacts = regexp.MustCompile(`(?s)^(?:Format|File Type): .*?(?:\s{2,}Summary: |$)`)

func (x xmlEntry) entry(base *url.URL) Entry {
	e := Entry{Page: -1}
	stated := false
	for _, l := range x.Links {
		address := resolve(base, l.Href)
		if picture := l.Rel == relImage || l.Rel == relThumb; picture && strings.HasPrefix(l.Href, embedded) {
			address = l.Href
		} else if picture && strings.HasPrefix(l.Type, "image/svg") {
			continue
		}
		if strings.HasPrefix(l.Rel, relAcquisition) {
			e.acquire(l, address)
			continue
		}
		if address == "" {
			continue
		}
		switch l.Rel {
		case relStream:
			if l.Count > 0 && l.Count <= comic.MaxPages && strings.Contains(address, pageMark) {
				e.Stream, e.Pages = address, l.Count
				if l.LastRead != nil {
					e.setLastRead(*l.LastRead)
				}
			}
		case relImage, "http://opds-spec.org/cover", "x-stanza-cover-image":
			e.Cover = address
		case relThumb, "http://opds-spec.org/thumbnail", "x-stanza-cover-image-thumbnail":
			e.Thumb = address
		case "alternate":
			if isFeed(l.Type) && strings.Contains(l.Type, "type=entry") {
				e.Full = address
			}
		case "self", "related", "start", "up", "search", "next", "previous", "collection":
		default:
			if isFeed(l.Type) && !strings.Contains(l.Type, "type=entry") && (e.Feed == "" || (l.Rel == "subsection" && !stated)) {
				e.Feed, stated = address, l.Rel == "subsection"
			}
		}
	}
	if !stated && (e.Stream != "" || e.Downloads() || e.Format != "" || e.Elsewhere) {
		e.Feed = "" // It is a comic, and this only leads to others like it.
	}
	if e.Cover == "" {
		e.Cover = e.Thumb
	}
	if e.Thumb == "" {
		e.Thumb = e.Cover
	}

	summary := x.Summary.plain()
	if summary == "" && e.Stream == "" {
		summary = x.Content.plain()
	}
	e.Info = comic.Info{
		Title:     strings.TrimLeft(comic.Clean(x.Title.plain()), progressIcons+" "),
		Summary:   comic.CleanParagraphs(fileFacts.ReplaceAllString(summary, "")),
		Publisher: comic.Clean(x.Publisher),
	}
	if e.Info.Title == "" {
		e.Info.Title = "Untitled"
	}
	join := func(list []string) string {
		var out []string
		for _, s := range list {
			if s = comic.Clean(s); s != "" && !slices.Contains(out, s) && len(out) < 6 {
				out = append(out, s)
			}
		}
		return strings.Join(out, ", ")
	}
	e.Info.Writer = join(x.Authors)
	var genres []string
	for _, c := range x.Category {
		if c.Label == "" {
			c.Label = c.Term
		}
		genres = append(genres, c.Label)
	}
	e.Info.Genre = join(genres)
	if y := comic.Clean(x.Issued); len(y) >= 4 && strings.Trim(y[:4], "0123456789") == "" {
		e.Info.Year = y[:4]
	}
	return e
}

// setLastRead takes over the server's last read page. The extension counts from
// one. Kavita counts from zero, and gives the number of pages when finished.
func (e *Entry) setLastRead(n int) {
	e.Finished = n >= e.Pages
	if !isKavita(e.Stream) || n == 0 {
		n-- // Kavita has nothing but zero for comics that are unread.
	}
	e.Page = min(max(n, -1), e.Pages-1)
}

var (
	lineBreak = regexp.MustCompile(`(?i)<(?:br|/p|/div|/li)\b[^>]*>`)
	anyTag    = regexp.MustCompile(`<[^>]*>`)
)

// plain returns the text without any markup.
func (t xmlText) plain() string {
	s := t.Text
	switch t.Type {
	case "xhtml":
		s = t.Inner
	case "html", "text/html":
	default:
		return strings.TrimSpace(s)
	}
	s = lineBreak.ReplaceAllString(s, "\n")
	return strings.TrimSpace(html.UnescapeString(anyTag.ReplaceAllString(s, "")))
}

var optional = regexp.MustCompile(`\{[^{}]*\?\}`)

// Search looks for query with the Search address of a feed.
func (c *Client) Search(ctx context.Context, search, query string) (*Feed, error) {
	if !strings.Contains(search, termsMark) {
		data, base, err := c.document(ctx, search)
		if err != nil {
			return nil, err
		}
		if search, err = searchTemplate(data, base); err != nil {
			return nil, err
		}
	}
	// Unlike a plus sign, %20 is a space everywhere in a URL.
	terms := strings.ReplaceAll(url.QueryEscape(query), "+", "%20")
	return c.Feed(ctx, strings.ReplaceAll(search, termsMark, terms))
}

func searchTemplate(data []byte, base *url.URL) (string, error) {
	var x struct {
		XMLName xml.Name `xml:"OpenSearchDescription"`
		URLs    []struct {
			Type     string `xml:"type,attr"`
			Template string `xml:"template,attr"`
		} `xml:"Url"`
	}
	if err := xml.NewDecoder(bytes.NewReader(data)).Decode(&x); err == nil {
		for _, u := range x.URLs {
			t := marks.Replace(u.Template)
			if t = resolve(base, optional.ReplaceAllString(t, "")); isFeed(u.Type) && strings.Contains(t, termsMark) {
				return t, nil
			}
		}
	}
	return "", errors.New("the server's search cannot be used")
}

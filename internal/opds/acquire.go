package opds

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"cbzread/internal/comic"
)

// maxFileBytes is far more than any comic needs.
const maxFileBytes = 8 << 30

// stalled is how long a download may go on without receiving anything.
var stalled = time.Minute

const relAcquisition = "http://opds-spec.org/acquisition"

// File is a comic as the server would send it.
type File struct {
	Address string
	Name    string // as in the feed; it may be empty
	Size    int64  // or 0 if it is not known
}

// acquire takes note of a link to the whole publication.
func (e *Entry) acquire(l xmlLink, address string) {
	switch strings.TrimPrefix(l.Rel, relAcquisition) {
	case "", "/open-access":
	case "/buy", "/borrow", "/subscribe":
		e.Elsewhere = true
		return
	default:
		return // A sample is not worth keeping.
	}
	if address == "" || len(l.Indirect) > 0 {
		// It is on another server, or this leads to something with the comic in it.
		e.Elsewhere = true
		return
	}
	kind, _, _ := mime.ParseMediaType(l.Type)
	ext := strings.ToLower(path.Ext(pathOf(address)))
	if f := cmp.Or(formats[ext], formats[kind]); f != "" {
		e.Format = cmp.Or(e.Format, f)
		return
	}
	if ext != ".cbz" && ext != ".zip" && !slices.Contains([]string{"application/vnd.comicbook+zip", "application/x-cbz", "application/zip"}, kind) {
		return
	}
	if e.File.Address == "" {
		e.File = File{Address: address, Name: fileName(l.Title, pathOf(address)), Size: max(l.Length, 0)}
	}
}

func pathOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return u.Path
}

// formats are what servers have besides CBZ.
var formats = map[string]string{
	"application/vnd.comicbook-rar": "CBR", "application/x-cbr": "CBR", "application/vnd.rar": "CBR", "application/x-rar-compressed": "CBR", ".cbr": "CBR", ".rar": "CBR",
	"application/x-cb7": "CB7", "application/x-7z-compressed": "CB7", ".cb7": "CB7",
	"application/x-cbt": "CBT", ".cbt": "CBT",
	"application/pdf": "PDF", ".pdf": "PDF",
	"application/epub+zip": "EPUB", ".epub": "EPUB",
	"application/x-mobipocket-ebook": "MOBI", ".mobi": "MOBI",
}

// fileName picks the first of the names that is one of a comic, without its
// extension. Kavita escapes them once more than needed.
func fileName(names ...string) string {
	for _, n := range names {
		if u, err := url.PathUnescape(n); err == nil {
			n = u
		}
		n = path.Base(strings.ReplaceAll(comic.Clean(n), `\`, "/"))
		if ext := path.Ext(n); strings.EqualFold(ext, ".cbz") || strings.EqualFold(ext, ".zip") {
			if n = strings.TrimSpace(strings.TrimSuffix(n, ext)); n != "" {
				return n
			}
		}
	}
	return ""
}

// Downloads reports whether the whole comic can be had from the server.
func (e Entry) Downloads() bool { return e.File.Address != "" }

// Why says why it cannot, if the server said anything about that.
func (e Entry) Why() string {
	switch {
	case e.Downloads():
		return ""
	case e.Format != "":
		return "This is a " + e.Format + " file, and cbzread can only keep CBZ files"
	case e.Elsewhere:
		return "This one can only be had from the server's website"
	}
	return "The server does not let you download this one"
}

// ErrMissing means that only this comic cannot be downloaded. After any other error
// the next one would most likely fail as well.
var ErrMissing = errors.New("the server does not have this file any more")

// Download gets a whole comic. It calls create with a name for the file, without an
// extension, and its size, which is 0 if unknown. It calls progress with the number
// of bytes so far.
func (c *Client) Download(ctx context.Context, e Entry, create func(name string, size int64) (io.Writer, error), progress func(int64)) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	resp, err := c.open(ctx, e.File.Address)
	if err != nil {
		var refused *Error
		if errors.As(err, &refused) {
			switch refused.status {
			case http.StatusForbidden, http.StatusUnauthorized:
				return &Error{msg: fmt.Sprintf("the server refused the download (HTTP %d); your account there may not be allowed to download", refused.status)}
			case http.StatusNotFound, http.StatusGone:
				return ErrMissing
			}
		}
		return err
	}
	defer resp.Body.Close()
	size := resp.ContentLength
	if resp.Uncompressed || size < 0 {
		size = e.File.Size
	}
	if size > maxFileBytes {
		return &Error{msg: "the file is too large"}
	}
	// What the server calls the file now is better than what is in the feed.
	sent := ""
	if _, params, err := mime.ParseMediaType(resp.Header.Get("Content-Disposition")); err == nil {
		sent = params["filename"]
	}
	name := fileName(sent)
	for _, n := range []string{e.File.Name, e.Info.Title} {
		if name == "" {
			name = n
		}
	}
	to, err := create(name, size)
	if err != nil {
		return err
	}
	timer := time.AfterFunc(stalled, func() { cancel(context.DeadlineExceeded) })
	defer timer.Stop()
	buf, done := make([]byte, 256<<10), int64(0)
	for {
		n, err := resp.Body.Read(buf)
		timer.Reset(stalled)
		if n > 0 {
			if done += int64(n); done > maxFileBytes {
				return &Error{msg: "the file is too large"}
			}
			if _, err := to.Write(buf[:n]); err != nil {
				return err
			}
			progress(done)
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			if cause := context.Cause(ctx); cause != nil {
				err = cause
			}
			return c.failed(err)
		}
	}
}

// Complete fetches all that the server knows about a comic for which the feed had
// only a part. What is not in there stays as it is.
func (c *Client) Complete(ctx context.Context, e Entry) (Entry, error) {
	data, base, err := c.document(ctx, e.Full)
	if err != nil {
		return e, err
	}
	full, err := parseEntry(data, base)
	if err != nil {
		return e, err
	}
	for _, f := range []struct{ to, from *string }{
		{&e.Info.Summary, &full.Info.Summary}, {&e.Info.Publisher, &full.Info.Publisher}, {&e.Info.Writer, &full.Info.Writer},
		{&e.Info.Artist, &full.Info.Artist}, {&e.Info.Genre, &full.Info.Genre}, {&e.Info.Year, &full.Info.Year},
	} {
		if len(*f.from) > len(*f.to) {
			*f.to = *f.from
		}
	}
	if e.Stream == "" {
		e.Stream, e.Pages, e.Page, e.Finished = full.Stream, full.Pages, full.Page, full.Finished
	}
	if !e.Downloads() {
		e.File, e.Format, e.Elsewhere = full.File, full.Format, full.Elsewhere
	}
	if e.Cover == "" {
		e.Cover, e.Thumb = full.Cover, full.Thumb
	}
	e.Full = ""
	return e, nil
}

// parseEntry reads a single entry. Codex sends it in a feed.
func parseEntry(data []byte, base *url.URL) (Entry, error) {
	var x struct {
		XMLName xml.Name
		xmlEntry
		Entries []xmlEntry `xml:"entry"`
	}
	if err := xml.NewDecoder(bytes.NewReader(data)).Decode(&x); err == nil {
		switch {
		case x.XMLName.Local == "entry":
			return x.xmlEntry.entry(base), nil
		case x.XMLName.Local == "feed" && len(x.Entries) == 1:
			return x.Entries[0].entry(base), nil
		}
	}
	return Entry{}, &Error{msg: "the server did not send what it knows about this one"}
}

// embedded is the start of a picture that is in the feed itself.
const embedded = "data:image/"

func embeddedImage(address string) ([]byte, error) {
	head, data, ok := strings.Cut(address, ",")
	if !ok || !strings.HasSuffix(head, ";base64") {
		return nil, &Error{msg: "the server sent an invalid picture"}
	}
	b, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(data), ""))
	if err != nil {
		return nil, &Error{msg: "the server sent an invalid picture"}
	}
	return b, nil
}

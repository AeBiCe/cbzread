// Package comic reads CBZ files. Everything in a CBZ is treated as hostile:
// nothing is extracted to disk and every size is capped.
package comic

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

const (
	MaxPages     = 5000 // in one comic
	maxEntries   = 20000
	MaxPageBytes = 64 << 20
	maxInfoBytes = 1 << 20
)

var errTooLarge = errors.New("entry exceeds the size limit")

// ErrNoPages means that a file has nothing to show.
var ErrNoPages = errors.New("no supported images in archive")

// Error says which file could not be opened, and why.
type Error struct {
	Path string
	Err  error
}

func (e *Error) Error() string { return e.Path + ": " + e.Err.Error() }
func (e *Error) Unwrap() error { return e.Err }

// Book is a readable comic. Page numbers start at zero. Implementations must
// be safe for concurrent use, since pages load in parallel.
type Book interface {
	// ID identifies the book within this run of the program.
	ID() string
	Info() Info
	PageCount() int
	// Page returns the encoded image of page n. It may be wider than width,
	// which only says how much is useful.
	Page(ctx context.Context, n, width int) ([]byte, error)
	Close() error
}

// File is a Book backed by a local CBZ file.
type File struct {
	path  string
	f     *os.File
	pages []*zip.File
	info  Info
}

// Open opens a CBZ file. Only the archive's directory and its ComicInfo.xml
// are read; pages are read on demand.
func Open(name string) (*File, error) {
	f, ok, err := openOutside(name)
	if ok {
		return opened(name, f, err)
	}
	// Check before opening: opening a FIFO would block.
	if st, err := os.Stat(name); err != nil {
		return nil, err
	} else if !st.Mode().IsRegular() {
		return nil, &Error{name, errors.New("not a regular file")}
	}
	f, err = os.Open(name)
	return opened(name, f, err)
}

func opened(name string, f *os.File, err error) (*File, error) {
	if err != nil {
		return nil, err
	}
	b, err := newFile(name, f)
	if err != nil {
		f.Close()
		return nil, &Error{name, err}
	}
	return b, nil
}

func newFile(name string, f *os.File) (*File, error) {
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	b := &File{path: name, f: f}
	if err := b.index(f, st.Size()); err != nil {
		return nil, err
	}
	if b.info.Title == "" && b.info.Series == "" {
		b.info.Title = titleFromPath(name)
	}
	return b, nil
}

// Identify checks that an open file is a comic, and returns its fingerprint and the
// number of its pages.
func Identify(f *os.File) (id string, pages int, err error) {
	b, err := newFile("", f)
	if err != nil {
		return "", 0, err
	}
	return b.Fingerprint(), b.PageCount(), nil
}

func titleFromPath(name string) string {
	base := filepath.Base(name)
	return Clean(strings.TrimSuffix(base, filepath.Ext(base)))
}

func (b *File) index(r io.ReaderAt, size int64) error {
	zr, err := zip.NewReader(r, size)
	// Page names are never used as file system paths, so unsafe ones are fine.
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return err
	}
	if len(zr.File) > maxEntries {
		return errors.New("too many files in archive")
	}
	seenInfo := false
	for _, e := range zr.File {
		if !e.Mode().IsRegular() {
			continue
		}
		name := strings.ReplaceAll(e.Name, `\`, "/")
		base := path.Base(name)
		if strings.HasPrefix(base, ".") || strings.HasPrefix(name, "__MACOSX/") {
			continue
		}
		if strings.EqualFold(name, "ComicInfo.xml") {
			// Only the first, as thousands of them can share the same data.
			if seenInfo {
				continue
			}
			seenInfo = true
			// Broken metadata should not stop anyone reading the comic.
			if data, err := readEntry(e, maxInfoBytes); err == nil {
				b.info, _ = parseInfo(data)
			}
			continue
		}
		if isImage(base) {
			b.pages = append(b.pages, e)
		}
	}
	if len(b.pages) == 0 {
		return ErrNoPages
	}
	if len(b.pages) > MaxPages {
		return errors.New("too many pages in archive")
	}
	sort.SliceStable(b.pages, func(i, j int) bool {
		return naturalLess(b.pages[i].Name, b.pages[j].Name)
	})
	return nil
}

func isImage(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg", ".jpe", ".png", ".webp", ".gif":
		return true
	}
	return false
}

func readEntry(e *zip.File, limit int64) ([]byte, error) {
	if e.UncompressedSize64 > uint64(limit) {
		return nil, errTooLarge
	}
	r, err := e.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	// The declared size can lie, so limit what is really read as well.
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errTooLarge
	}
	return data, nil
}

func (b *File) ID() string     { return b.path }
func (b *File) Info() Info     { return b.info }
func (b *File) PageCount() int { return len(b.pages) }
func (b *File) Close() error   { return b.f.Close() }

func (b *File) Page(ctx context.Context, n, _ int) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if n < 0 || n >= len(b.pages) {
		return nil, fmt.Errorf("page %d out of range", n)
	}
	return readEntry(b.pages[n], MaxPageBytes)
}

// Fingerprint identifies the comic by its pages. It stays the same when the
// file is moved or renamed, or its metadata changes. Reading it is quick,
// because the archive's directory has a checksum of every page.
func (b *File) Fingerprint() string {
	h := sha256.New()
	for _, p := range b.pages {
		binary.Write(h, binary.LittleEndian, p.CRC32)
		binary.Write(h, binary.LittleEndian, p.UncompressedSize64)
	}
	return "cbz:" + hex.EncodeToString(h.Sum(nil)[:16])
}

// PageHeader returns up to the first 64 KiB of page n, enough to find the
// dimensions of nearly every image.
func (b *File) PageHeader(n int) ([]byte, error) {
	if n < 0 || n >= len(b.pages) {
		return nil, fmt.Errorf("page %d out of range", n)
	}
	r, err := b.pages[n].Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(io.LimitReader(r, 64<<10))
}

// Less orders names in the way that the library does.
func Less(a, b string) bool { return naturalLess(a, b) }

// naturalLess orders strings so that "page 2" comes before "page 10".
func naturalLess(a, b string) bool {
	ra, rb := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	i, j := 0, 0
	for i < len(ra) && j < len(rb) {
		if isDigit(ra[i]) && isDigit(rb[j]) {
			na, ni := digits(ra, i)
			nb, nj := digits(rb, j)
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			i, j = ni, nj
			continue
		}
		if ra[i] != rb[j] {
			return ra[i] < rb[j]
		}
		i++
		j++
	}
	if len(ra)-i != len(rb)-j {
		return len(ra)-i < len(rb)-j
	}
	return a < b
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }

// digits returns the run of digits at i without leading zeros, and its end.
func digits(r []rune, i int) (string, int) {
	end := i
	for end < len(r) && isDigit(r[end]) {
		end++
	}
	return strings.TrimLeft(string(r[i:end]), "0"), end
}

// Clean makes untrusted text safe to show on a single line. It drops control
// and formatting characters, such as those that reverse text direction.
func Clean(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case r == unicode.ReplacementChar, unicode.In(r, unicode.Cc, unicode.Cf):
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 2000 {
		s = string(r[:2000])
	}
	return s
}

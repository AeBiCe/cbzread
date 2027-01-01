package comic

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

type item struct{ name, data string }

func zipBytes(t testing.TB, items ...item) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, it := range items {
		f, err := w.Create(it.name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(it.data))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func write(t testing.TB, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestOpen(t *testing.T) {
	p := write(t, "Some Comic.cbz", zipBytes(t,
		item{"page10.jpg", "ten"}, item{"page2.JPG", "two"}, item{"../../page1.png", "one"},
		item{"__MACOSX/page1.jpg", "junk"}, item{".hidden.jpg", "junk"}, item{"notes.txt", "junk"},
	))
	b, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	var got []string
	for i := range b.PageCount() {
		data, err := b.Page(context.Background(), i, 0)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, string(data))
	}
	if want := []string{"one", "two", "ten"}; !slices.Equal(got, want) {
		t.Errorf("pages = %q, want %q", got, want)
	}
	if b.Info().Name() != "Some Comic" {
		t.Errorf("name = %q", b.Info().Name())
	}
	for _, n := range []int{-1, 3} {
		if _, err := b.Page(context.Background(), n, 0); err == nil {
			t.Errorf("page %d: no error", n)
		}
	}
}

func TestComicInfo(t *testing.T) {
	p := write(t, "x.cbz", zipBytes(t, item{"1.jpg", ""}, item{"ComicInfo.xml", `<?xml version="1.0" encoding="utf-8"?>
<ComicInfo><Title>The
 Start` + "\u202e" + `</Title><Series>Saga</Series><Number>3</Number><Year>2020</Year></ComicInfo>`}))
	b, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if got := b.Info(); got.Name() != "Saga #3: The Start" || !slices.Equal(got.Details(), []string{"2020"}) {
		t.Errorf("info = %+v", got)
	}
}

func TestFingerprint(t *testing.T) {
	id := func(items ...item) string {
		b, err := Open(write(t, "x.cbz", zipBytes(t, items...)))
		if err != nil {
			t.Fatal(err)
		}
		defer b.Close()
		return b.Fingerprint()
	}
	same := id(item{"1.jpg", "a"}, item{"2.jpg", "b"})
	if id(item{"x/01.jpg", "a"}, item{"x/02.jpg", "b"}, item{"ComicInfo.xml", "<ComicInfo/>"}) != same {
		t.Error("names or metadata changed it")
	}
	if id(item{"1.jpg", "b"}, item{"2.jpg", "a"}) == same || id(item{"1.jpg", "a"}) == same {
		t.Error("different pages have the same one")
	}
}

func TestBadInfoIsIgnored(t *testing.T) {
	for _, x := range []string{
		"", "<ComicInfo", "<Other/>", strings.Repeat("<a>", 100000),
		`<!DOCTYPE x [<!ENTITY a "aaaa">]><ComicInfo><Title>&a;</Title></ComicInfo>`,
		strings.Repeat("x", maxInfoBytes+1),
	} {
		b, err := Open(write(t, "x.cbz", zipBytes(t, item{"1.jpg", ""}, item{"ComicInfo.xml", x})))
		if err != nil {
			t.Fatal(err)
		}
		if b.Info().Name() != "x" {
			t.Errorf("name = %q", b.Info().Name())
		}
		b.Close()
	}
}

func TestRejectsOversizedPage(t *testing.T) {
	data := zipBytes(t, item{"1.jpg", strings.Repeat("\x00", MaxPageBytes+1)})
	check := func(data []byte) {
		t.Helper()
		b, err := Open(write(t, "x.cbz", data))
		if err != nil {
			t.Fatal(err)
		}
		defer b.Close()
		if got, err := b.Page(context.Background(), 0, 0); err == nil {
			t.Errorf("read %d bytes without an error", len(got))
		}
	}
	check(data)
	// The same bomb, but claiming to be ten bytes long.
	dir := bytes.Index(data, []byte("PK\x01\x02"))
	binary.LittleEndian.PutUint32(data[dir+24:], 10)
	check(data)
}

func TestRejectsNonComics(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "fifo.cbz")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		fifo, t.TempDir(), "/nonexistent.cbz",
		write(t, "a.cbz", []byte("not a zip")),
		write(t, "b.cbz", zipBytes(t, item{"readme.txt", "x"})),
	} {
		if b, err := Open(p); err == nil {
			b.Close()
			t.Errorf("%s: no error", p)
		}
	}
}

func TestScan(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	plain := zipBytes(t, item{"1.jpg", ""})
	saga := func(n string) []byte {
		return zipBytes(t, item{"1.jpg", ""}, item{"ComicInfo.xml", "<ComicInfo><Series>Saga</Series><Number>" + n + "</Number></ComicInfo>"})
	}
	for name, data := range map[string][]byte{
		"Alone.cbz": plain, "broken.cbz": nil, "other.pdf": nil,
		"x/s10.cbz": saga("10"), "s9.CBZ": saga("9"),
		"saga/bonus.cbz":     plain, // Grouped by folder with the named ones.
		"Monster/Vol 10.cbz": plain, "Monster/Vol 9.cbz": plain,
	} {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, data, 0o600)
	}
	os.WriteFile(filepath.Join(outside, "secret.cbz"), plain, 0o600)
	os.Symlink(outside, filepath.Join(dir, "link"))
	os.Symlink(filepath.Join(outside, "secret.cbz"), filepath.Join(dir, "link.cbz"))
	var es []Entry
	problems := 0
	Scan(context.Background(), []string{dir, dir, "/nonexistent"},
		func(e Entry) { es = append(es, e) }, func(error) { problems++ })
	var got []string
	for _, s := range GroupSeries(es) {
		line := strings.ToLower(s.Name) + ":"
		for _, e := range s.Issues {
			line += " " + e.Info.IssueName()
		}
		got = append(got, line)
	}
	want := []string{"alone: Alone", "broken: broken", "monster: Vol 9 Vol 10", "saga: bonus #9 #10"}
	if !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
	if problems != 1 {
		t.Errorf("%d problems", problems)
	}
}

func TestDetails(t *testing.T) {
	i, err := parseInfo([]byte(`<ComicInfo><Writer>W</Writer><Penciller>P</Penciller><Publisher>Image</Publisher>
		<Year>2012</Year><Month>3</Month><Summary>One.&#10;&#10; Two.</Summary></ComicInfo>`))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Written by W", "Art by P", "Image · March 2012"}; !slices.Equal(i.Details(), want) {
		t.Errorf("details = %q", i.Details())
	}
	if i.Summary != "One.\nTwo." {
		t.Errorf("summary = %q", i.Summary)
	}
}

func TestSeriesDetails(t *testing.T) {
	s := Series{Issues: []Entry{
		{Err: errTooLarge},
		{Path: "a", Info: Info{Writer: "A, B", Publisher: "P", Year: "2014"}},
		{Info: Info{Writer: "B, C", Artist: "V, W, X, Y, Z", Publisher: "P", Year: "2012"}},
	}}
	if want := []string{"Written by A, B, C", "Art by V, W, X, Y and others", "P · 2012–2014"}; !slices.Equal(s.Details(), want) {
		t.Errorf("details = %q", s.Details())
	}
	if s.Cover().Path != "a" {
		t.Error("cover is from an unreadable issue")
	}
}

func TestMatches(t *testing.T) {
	s := Series{Name: "Hellboy", Issues: []Entry{{Info: Info{Title: "Seed of Destruction", Writer: "Mike Mignola", Publisher: "Dark Horse"}}}}
	for query, want := range map[string]bool{
		"": true, "  ": true, "hell": true, "HORSE hellboy": true, "mignola seed": true, "hell batman": false, "horsemike": false,
	} {
		if s.Matches(query) != want {
			t.Errorf("Matches(%q) = %v", query, !want)
		}
	}
}

func TestNaturalLess(t *testing.T) {
	want := []string{"", "1", "2", "002b", "10", "a1", "A2", "a10", "b"}
	got := slices.Clone(want)
	slices.Reverse(got)
	slices.SortFunc(got, func(a, b string) int {
		switch {
		case naturalLess(a, b):
			return -1
		case naturalLess(b, a):
			return 1
		}
		return 0
	})
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func FuzzOpen(f *testing.F) {
	f.Add(zipBytes(f, item{"1.jpg", "x"}, item{"ComicInfo.xml", "<ComicInfo><Title>a</Title></ComicInfo>"}))
	f.Fuzz(func(t *testing.T, data []byte) {
		b := &File{path: "x"}
		if b.index(bytes.NewReader(data), int64(len(data))) != nil {
			return
		}
		for i := range min(b.PageCount(), 4) {
			if data, err := b.Page(context.Background(), i, 0); err == nil && len(data) > MaxPageBytes {
				t.Error("page over the limit")
			}
		}
		if _, err := b.Page(context.Background(), b.PageCount(), 0); err == nil || errors.Is(err, errTooLarge) {
			t.Error("read past the last page")
		}
	})
}

// TestManyInfos has the same metadata many times, which takes hardly any space.
func TestManyInfos(t *testing.T) {
	items := []item{{"1.jpg", ""}, {"ComicInfo.xml", "<ComicInfo><Title>First</Title></ComicInfo>"}}
	big := "<ComicInfo><Title>Other</Title>" + strings.Repeat("<a/>", 200_000) + "</ComicInfo>"
	for range 300 {
		items = append(items, item{"comicinfo.XML", big})
	}
	p := write(t, "x.cbz", zipBytes(t, items...))
	start := time.Now()
	b, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if took := time.Since(start); b.Info().Title != "First" || took > time.Second {
		t.Errorf("got %q in %v", b.Info().Title, took)
	}
}

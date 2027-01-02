package comic

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// files makes an archive with so many empty files, whose names end in ext.
func files(t *testing.T, n int, ext string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "a.cbz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z := zip.NewWriter(f)
	for i := range n {
		z.CreateHeader(&zip.FileHeader{Name: fmt.Sprint(i, ext)})
	}
	z.Close()
	return path
}

func TestTooMuch(t *testing.T) {
	for what, path := range map[string]string{
		"files": files(t, maxEntries+1, ".txt"),
		"pages": files(t, MaxPages+1, ".jpg"),
	} {
		if _, err := Open(path); err == nil || !strings.Contains(err.Error(), "too many "+what) {
			t.Errorf("%s: %v", what, err)
		}
	}
	if got := Clean(strings.Repeat("x", 3000)); len(got) != 2000 {
		t.Errorf("%d letters", len(got))
	}
	if got := CleanParagraphs(strings.Repeat("x\n\n", 90)); strings.Count(got, "\n") != 49 {
		t.Errorf("%d lines", strings.Count(got, "\n")+1)
	}
	if cleanDate("-1") != "" || cleanDate("0") != "" || cleanDate("2021") != "2021" {
		t.Error("dates")
	}
}

func TestPages(t *testing.T) {
	b, err := Open(files(t, 2, ".jpg"))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{-1, 2} {
		if _, err := b.Page(context.Background(), n, 0); err == nil {
			t.Errorf("there is a page %d", n)
		}
		if _, err := b.PageHeader(n); err == nil {
			t.Errorf("there is a page %d", n)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := b.Page(ctx, 0, 0); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	b.Close()
	if _, err := b.Page(context.Background(), 0, 0); err == nil {
		t.Error("read a closed file")
	}
	if _, err := b.PageHeader(0); err == nil {
		t.Error("read a closed file")
	}
	if _, _, err := Identify(b.f); err == nil {
		t.Error("identified a closed file")
	}
}

// other stands for a process that lists folders and opens files for this one.
type other struct{ err error }

func (o other) Files(dir string) ([]Listed, bool, error) {
	return []Listed{{Name: "a.cbz"}, {Name: "b.cbz"}}, true, o.err
}

func (o other) Open(string) (*os.File, bool, error) { return nil, true, errors.New("no") }

func TestScanOutside(t *testing.T) {
	SetOutside(other{errors.New("only a part")})
	defer outside.Store(nil)
	ctx, cancel := context.WithCancel(context.Background())
	found, problems := 0, 0
	Scan(ctx, []string{t.TempDir()}, func(e Entry) {
		if found++; e.Err == nil {
			t.Error("no error")
		}
		cancel() // The window is closed.
	}, func(error) { problems++ })
	if found != 1 || problems != 1 {
		t.Errorf("found %d, %d problems", found, problems)
	}
}

func TestScanEnds(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a.cbz"), nil, 0o600)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	Scan(ctx, []string{dir}, func(e Entry) { t.Errorf("found %+v", e) }, func(error) {})
	if _, ok := ScanFile([]string{dir}, "/elsewhere/a.cbz"); ok {
		t.Error("found one that is in none of the folders")
	}
	if os.Getuid() == 0 {
		return
	}
	os.Mkdir(filepath.Join(dir, "closed"), 0)
	problems := 0
	Scan(context.Background(), []string{dir}, func(Entry) {}, func(error) { problems++ })
	if problems != 1 {
		t.Errorf("%d problems", problems)
	}
}

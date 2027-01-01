package main

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"testing"

	"cbzread/internal/comic"
	"cbzread/internal/sandbox"
	"cbzread/internal/theme"
)

// pair is a connection like the one between the parent and the reader.
func pair(t *testing.T) (a, b *os.File) {
	t.Helper()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatal(err)
	}
	return os.NewFile(uintptr(fds[0]), "a"), os.NewFile(uintptr(fds[1]), "b")
}

// write makes a comic with a single page, which has the name of the file.
func write(path string) {
	os.MkdirAll(filepath.Dir(path), 0o700)
	f, _ := os.Create(path)
	z := zip.NewWriter(f)
	w, _ := z.Create("1.png")
	io.WriteString(w, filepath.Base(path))
	z.Close()
	f.Close()
}

// The same from inside the real sandbox, which itself does not allow the folder.
func TestFilesInSandbox(t *testing.T) {
	if sandbox.Version() == 0 {
		t.Skip("no Landlock")
	}
	s := testSession(t)
	dir := t.TempDir()
	write(filepath.Join(dir, "a.cbz"))
	write(filepath.Join(dir, "S/b.cbz"))
	if _, err := s.addFolder(dir); err != nil {
		t.Fatal(err)
	}
	s.exe, _ = os.Executable()
	s.confined = true
	s.setup.Wrong = "files in " + dir // For standIn.
	if code := s.run(); code != 22 {
		t.Errorf("exit code %d, want 22 for both comics", code)
	}
}

// The reader gets at the comics of a folder that was added while it runs, and at
// nothing else.
func TestFiles(t *testing.T) {
	s := testSession(t)
	dir, other := t.TempDir(), t.TempDir()
	strange := "S/b\xff.cbz" // Not valid text.
	for _, p := range []string{"a.cbz", strange, "S/c.CBZ"} {
		write(filepath.Join(dir, p))
	}
	os.WriteFile(filepath.Join(dir, "notes.txt"), nil, 0o600)
	write(filepath.Join(other, "secret.cbz"))
	os.Symlink(filepath.Join(other, "secret.cbz"), filepath.Join(dir, "link.cbz"))
	os.Symlink(other, filepath.Join(dir, "way"))
	syscall.Mkfifo(filepath.Join(dir, "fifo.cbz"), 0o600)

	parent, reader := pair(t)
	ended := make(chan error, 1)
	go func() { ended <- serve(parent, s.setup, s.do, nil) }()
	l, _, err := newLink(reader, func(theme.Palette) {})
	if err != nil {
		t.Fatal(err)
	}
	added, err := s.addFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	o := &outside{l: l, index: map[string]int{}}
	o.add(dir, added.Index)
	files, ok, err := o.Files(dir)
	var names []string
	for _, f := range files {
		names = append(names, f.Name)
	}
	slices.Sort(names)
	if !ok || err != nil || !slices.Equal(names, []string{strange, "S/c.CBZ", "a.cbz"}) {
		t.Fatalf("%q, %v, %v", names, ok, err)
	}
	if _, ok, _ := o.Files(other); ok {
		t.Error("another folder")
	}
	for _, name := range []string{"link.cbz", "way/secret.cbz", "../" + filepath.Base(other) + "/secret.cbz", "notes.txt", "fifo.cbz", "none.cbz"} {
		if a, err := l.ask(request{Do: doFile, Index: added.Index, File: []byte(name)}); err == nil || a.file != nil {
			t.Errorf("got %s", name)
		}
	}
	for _, i := range []int{-1, 0, 1, 99} { // The sandbox is for those.
		if _, err := l.ask(request{Do: doFiles, Index: i}); err == nil {
			t.Errorf("listed folder %d", i)
		}
	}

	// Every request gets its own file, also if there are many at once.
	var wg sync.WaitGroup
	for range 20 {
		for _, name := range names {
			wg.Go(func() {
				f, ok, err := o.Open(filepath.Join(dir, name))
				if !ok || err != nil {
					t.Errorf("%q: %v, %v", name, ok, err)
					return
				}
				defer f.Close()
				st, _ := f.Stat()
				z, err := zip.NewReader(f, st.Size())
				if err != nil {
					t.Error(err)
					return
				}
				p, _ := z.File[0].Open()
				if data, _ := io.ReadAll(p); string(data) != filepath.Base(name) {
					t.Errorf("%q has %q", name, data)
				}
				if _, err := f.Write([]byte("x")); err == nil {
					t.Error("it can be changed")
				}
			})
		}
	}
	wg.Wait()

	comic.SetOutside(o)
	defer comic.SetOutside(&outside{})
	n := 0
	comic.Scan(t.Context(), []string{dir}, func(e comic.Entry) {
		if n++; e.Err != nil || e.Root != dir || e.Added.IsZero() {
			t.Errorf("%+v", e)
		}
	}, func(err error) { t.Error(err) })
	if n != 3 {
		t.Errorf("found %d", n)
	}
	syscall.Shutdown(int(reader.Fd()), syscall.SHUT_RDWR) // As if the reader ended.
	<-ended
	reader.Close()
	parent.Close()
}

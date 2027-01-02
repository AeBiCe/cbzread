package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"cbzread/internal/config"
	"cbzread/internal/sandbox"
)

// under lists the files below a folder.
func under(dir string) []string {
	var all []string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if rel, _ := filepath.Rel(dir, p); rel != "." {
			all = append(all, rel)
		}
		return nil
	})
	return all
}

func TestDownloads(t *testing.T) {
	s := testSession(t)
	if _, err := s.newDownload(0, "", "a"); err == nil {
		t.Error("saved something before the user picked a folder")
	}
	dir := t.TempDir()
	if r, err := s.setDownloads(dir); err != nil || r.Folder != dir || r.Index != 2 || len(under(dir)) != 0 {
		t.Fatal(r, err, under(dir))
	}
	if got := s.load().setup; got.Downloads != dir || got.FixedDownloads || !slices.Contains(got.Folders, dir) {
		t.Errorf("after starting again: %+v", got)
	}
	// One inside the library is not added to it again.
	inner := filepath.Join(dir, "Inner")
	os.Mkdir(inner, 0o700)
	if r, err := s.setDownloads(inner); err != nil || r.Index != -1 || s.downloadsTo() != inner {
		t.Error(r, err)
	}
	s.setDownloads(dir)
	os.Remove(inner)

	// An existing file stays as it is, and a name cannot lead elsewhere.
	os.WriteFile(filepath.Join(dir, "a.cbz"), []byte("mine"), 0o600)
	other := t.TempDir()
	os.Symlink(other, filepath.Join(dir, "link"))
	for _, c := range []struct{ series, name, want string }{
		{"", "a", "a (2).cbz"},
		{"", "../../b", "-..-b.cbz"},
		{"..", "", "Comic.cbz"},
		{"S/T: 1", ".hidden\x00", "S-T - 1/hidden.cbz"},
		{"", strings.Repeat("ü", 300), strings.Repeat("ü", 90) + ".cbz"},
	} {
		r, err := s.newDownload(0, c.series, c.name)
		if err != nil {
			t.Errorf("%q: %v", c, err)
			continue
		}
		r.file.WriteString("new")
		r.file.Close()
		got, err := s.endDownload(r.Index, true)
		if data, _ := os.ReadFile(got.Folder); err != nil || got.Folder != filepath.Join(dir, c.want) || string(data) != "new" {
			t.Errorf("%q became %q, %v", c, got.Folder, err)
		}
		if _, err := s.endDownload(r.Index, true); err == nil {
			t.Error("ended twice")
		}
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "a.cbz")); string(data) != "mine" {
		t.Error("replaced a file")
	}
	if _, err := s.newDownload(0, "link", "a"); err == nil || len(under(other)) != 0 {
		t.Error("a link led out of the folder")
	}

	// There is a limit, and nothing incomplete is left at the end.
	before := under(dir)
	for range mostDownloads {
		if r, err := s.newDownload(0, "New", "c"); err != nil {
			t.Error(err)
		} else {
			r.file.Close()
		}
	}
	if _, err := s.newDownload(0, "New", "c"); err == nil {
		t.Error("there is no limit")
	}
	s.dropDownloads()
	if got := under(dir); !slices.Equal(got, before) {
		t.Errorf("left behind: %q", got)
	}
	if _, err := s.newDownload(0, "", "c"); err == nil {
		t.Error("saved something after the end")
	}

	// The user can also pick another folder for some of them.
	s = s.load()
	usb := t.TempDir()
	if _, err := s.newDownload(1, "", "a"); err == nil {
		t.Error("saved something in a folder that nobody picked")
	}
	if r, err := s.allowOnce(dir, dir); err != nil || r.Index != 0 {
		t.Error(r, err)
	}
	for range 2 {
		if r, err := s.allowOnce(usb, dir); err != nil || r.Index != 1 || r.Folder != usb {
			t.Error(r, err)
		}
	}
	if r, err := s.newDownload(1, "", "a"); err != nil {
		t.Error(err)
	} else if got, err := s.endDownload(r.Index, true); err != nil || got.Folder != filepath.Join(usb, "a.cbz") {
		t.Error(got, err)
	}
	if s.downloadsTo() != dir || slices.Contains(s.load().setup.Folders, usb) {
		t.Error("it was for once, but stays")
	}
	for _, i := range []int{-1, 2} {
		if _, err := s.newDownload(i, "", "a"); err == nil {
			t.Error("saved something in folder ", i)
		}
	}

	// A folder that is no longer in the library is not used.
	s.change(func(a *config.Added) error { a.Folders = nil; return nil })
	if got := s.downloadsTo(); got != "" {
		t.Errorf("still %q", got)
	}
	// That in the config file counts, and is part of the library.
	os.WriteFile(s.config, []byte(`{"downloads": "`+dir+`"}`), 0o600)
	s = s.load()
	if got := s.setup; got.Downloads != dir || !got.FixedDownloads || got.FixedFolders != 1 || got.Folders[0] != dir {
		t.Errorf("from the config file: %+v", got)
	}
	if _, err := s.pickDownloads(); err == nil {
		t.Error("changed what is in the config file")
	}
}

// The reader can fill the files that it gets although the sandbox allows it nothing else
// in the folder.
func TestDownloadsInSandbox(t *testing.T) {
	if sandbox.Version() == 0 {
		t.Skip("no Landlock")
	}
	s := testSession(t)
	dir := t.TempDir()
	if _, err := s.setDownloads(dir); err != nil {
		t.Fatal(err)
	}
	s.exe, _ = os.Executable()
	s.confined = true
	s.setup.Wrong = "save in " + dir // For standIn.
	if code := s.run(); code != 30 {
		t.Errorf("exit code %d", code)
	}
	if got := under(dir); !slices.Equal(got, []string{"S", "S/Two (2).cbz", "S/Two.cbz"}) {
		t.Errorf("there are %q", got)
	}
}

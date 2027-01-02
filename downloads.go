package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"cbzread/internal/config"
	"cbzread/internal/ui"
)

// The reader downloads comics, as only it has the network, but the sandbox does not let
// it write to the user's folders. So the parent makes each file, and passes it on open.
// The reader can fill new files that way. It cannot name a folder, replace a file or
// make one that is not a CBZ file.

// mostDownloads is how many files can be open for the reader at the same time.
const mostDownloads = 4

// download is a file that the reader is still writing.
type download struct {
	root *os.Root // the folder for downloads
	path string   // of that
	dir  string   // in there, for the series; "." for none
	part string   // the name of the file for now
	name string   // what it will be called, without the extension
}

// downloadsTo returns the folder for downloads, or "" if the user has to pick one. One
// that is no longer in the library does not count, since nobody would find them there.
func (p *session) downloadsTo() string {
	added, _, err := config.LoadAdded(p.added)
	if err != nil {
		return ""
	}
	return downloadFolder(p.settings.Downloads, added.Downloads, slices.Concat(p.settings.Folders[:p.setup.FixedFolders], added.Folders))
}

func downloadFolder(fixed, added string, library []string) string {
	if fixed != "" {
		return fixed
	}
	if added != "" && slices.ContainsFunc(library, func(f string) bool { return inside(f, added) }) {
		return added
	}
	return ""
}

// pickDownloads lets the user pick the folder for downloads. It becomes part of the
// library, unless it is inside one of its folders already.
func (p *session) pickDownloads() (reply, error) {
	if p.settings.Downloads != "" {
		return reply{}, errors.New("the folder for downloads is set in config.json")
	}
	path, err := p.pick(ui.PickDownloads, p.downloadsTo(), "")
	if err != nil || path == "" {
		return reply{}, err
	}
	return p.setDownloads(path)
}

// pickOnce lets the user pick a folder for the next downloads only. The reader gets a
// number for it, which is 0 for the usual one. It does not become part of the library.
func (p *session) pickOnce() (reply, error) {
	usual := p.downloadsTo()
	p.mu.Lock()
	start := p.onceFrom
	p.mu.Unlock()
	if start == "" {
		start = usual
	}
	path, err := p.pick(ui.PickDownloads, start, usual)
	if err != nil || path == "" {
		return reply{}, err
	}
	return p.allowOnce(path, usual)
}

func (p *session) allowOnce(path, usual string) (reply, error) {
	if path == usual {
		return reply{Folder: path}, nil
	}
	if err := canSave(path); err != nil {
		return reply{}, err
	}
	p.mu.Lock()
	p.onceFrom = path
	p.mu.Unlock()
	p.saving.Lock()
	defer p.saving.Unlock()
	i := slices.Index(p.once, path)
	if i < 0 {
		i = len(p.once)
		p.once = append(p.once, path)
	}
	return reply{Folder: path, Index: i + 1}, nil
}

// canSave reports why files cannot be made in a folder, if so.
func canSave(path string) error {
	root, err := os.OpenRoot(path)
	if err != nil {
		return err
	}
	defer root.Close()
	test := "cbzread-" + rand.Text()
	f, err := root.OpenFile(test, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("cbzread cannot save anything in %s: %w", path, reason(err))
	}
	f.Close()
	return root.Remove(test)
}

func (p *session) setDownloads(path string) (reply, error) {
	if err := canSave(path); err != nil {
		return reply{}, err
	}
	r := reply{Folder: path, Index: -1}
	added, _, err := config.LoadAdded(p.added)
	if err != nil {
		return reply{}, err
	}
	library := slices.Concat(p.settings.Folders[:p.setup.FixedFolders], added.Folders)
	if !slices.ContainsFunc(library, func(f string) bool { return inside(f, path) }) {
		if r, err = p.addFolder(path); err != nil {
			return reply{}, err
		}
	}
	return r, p.change(func(a *config.Added) error {
		a.Downloads = path
		return nil
	})
}

// reason leaves out what the error was about.
func reason(err error) error {
	if e := (*fs.PathError)(nil); errors.As(err, &e) {
		return e.Err
	}
	return err
}

// newDownload makes a file for a comic, in a folder for its series if there is one.
// where is 0 for the usual place, or comes from pickOnce.
func (p *session) newDownload(where int, series, name string) (reply, error) {
	to := p.downloadsTo()
	p.saving.Lock()
	defer p.saving.Unlock()
	if where != 0 {
		if where < 0 || where > len(p.once) {
			return reply{}, errors.New("there is no such folder")
		}
		to = p.once[where-1]
	}
	if to == "" {
		return reply{}, errors.New("there is no folder for downloads")
	}
	if p.downloads == nil {
		return reply{}, errors.New("cbzread is closing")
	}
	if len(p.downloads) >= mostDownloads {
		return reply{}, errors.New("too many downloads at once")
	}
	root, err := os.OpenRoot(to)
	if err != nil {
		return reply{}, err
	}
	d := &download{root: root, path: to, dir: ".", name: safeName(name)}
	if d.name == "" {
		d.name = "Comic"
	}
	if s := safeName(series); s != "" {
		d.dir = s
		err := root.Mkdir(s, 0o777)
		if err == nil {
			p.made = append(p.made, filepath.Join(to, s))
		} else if !errors.Is(err, fs.ErrExist) {
			root.Close()
			return reply{}, err
		}
	}
	// Nothing looks at a file like this until it is complete.
	d.part = path.Join(d.dir, d.name+"-"+rand.Text()[:8]+".part")
	f, err := root.OpenFile(d.part, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o666)
	if err != nil {
		p.drop(d)
		return reply{}, err
	}
	p.lastDownload++
	p.downloads[p.lastDownload] = d
	return reply{Index: p.lastDownload, file: f}, nil
}

// endDownload gives a file its real name, or removes it.
func (p *session) endDownload(i int, keep bool) (reply, error) {
	p.saving.Lock()
	defer p.saving.Unlock()
	d := p.downloads[i]
	if d == nil {
		return reply{}, errors.New("there is no such download")
	}
	delete(p.downloads, i)
	if !keep {
		p.drop(d)
		return reply{}, nil
	}
	name, err := d.keep()
	if err != nil {
		p.drop(d)
		return reply{}, err
	}
	d.root.Close()
	return reply{Folder: filepath.Join(d.path, name)}, nil
}

// dropDownloads removes what is not complete when the reader has ended.
func (p *session) dropDownloads() {
	p.saving.Lock()
	defer p.saving.Unlock()
	for _, d := range p.downloads {
		p.drop(d)
	}
	p.downloads = nil
}

// drop removes a file, and the folder that was made for it if nothing else is in there.
func (p *session) drop(d *download) {
	d.root.Remove(d.part)
	if slices.Contains(p.made, filepath.Join(d.path, d.dir)) {
		d.root.Remove(d.dir) // This fails if there is something in it.
	}
	d.root.Close()
}

// keep returns the new name. It never replaces another file.
func (d *download) keep() (string, error) {
	for i := 1; i < 1000; i++ {
		name := path.Join(d.dir, d.name+".cbz")
		if i > 1 {
			name = path.Join(d.dir, fmt.Sprintf("%s (%d).cbz", d.name, i))
		}
		// An empty file takes the name first, as renaming would replace whatever has it.
		f, err := d.root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		f.Close()
		if err := d.root.Rename(d.part, name); err != nil {
			d.root.Remove(name)
			return "", err
		}
		return name, nil
	}
	return "", errors.New("there are too many files with this name")
}

// safeName turns a name from a server into that of a single file or folder, also for
// file systems that come from Windows. It returns "" if nothing is left of it.
func safeName(s string) string {
	s = strings.ReplaceAll(s, ": ", " - ")
	s = strings.Map(func(r rune) rune {
		switch {
		case strings.ContainsRune(`/\:`, r):
			return '-'
		case strings.ContainsRune(`<>"|?*`, r), r == utf8.RuneError, unicode.In(r, unicode.Cc, unicode.Cf):
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	for len(s) > 180 { // File names can have 255 bytes, and there is more to come.
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	return strings.Trim(s, " .") // With a dot in front it would be hidden.
}

// newDownload is the reader's side of it.
func (l *link) newDownload(where int, series, name string) (*ui.NewFile, error) {
	a, err := l.ask(request{Do: doNewDownload, Index: where, Series: short(series), Name: short(name)})
	if err != nil {
		return nil, err
	}
	end := func(do string) (string, error) {
		a, err := l.ask(request{Do: do, Index: a.Index})
		return a.Folder, err
	}
	if a.file == nil {
		end(doDropDownload)
		return nil, errors.New("the file could not be opened")
	}
	return &ui.NewFile{
		File: a.file,
		Keep: func() (string, error) { return end(doKeepDownload) },
		Drop: func() { end(doDropDownload) },
	}, nil
}

// short keeps a request below longRequest. What is left is still longer than what the
// parent makes of it.
func short(s string) string {
	if r := []rune(s); len(r) > 200 {
		return string(r[:200])
	}
	return s
}

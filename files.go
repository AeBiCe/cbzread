package main

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"cbzread/internal/comic"
)

// The sandbox of the reader is fixed when it starts. So that a folder which the user
// adds later can be shown at once, the parent opens the comics in there and passes
// them on, one open file at a time. The parent does not read them.

// listed is a comic in such a folder. Names of files need not be valid text.
type listed struct {
	Name  []byte
	Added time.Time
}

// files lists the comics in a folder that was added since the reader started.
func (p *session) files(i int) ([]listed, error) {
	root, err := p.grantedFolder(i)
	if err != nil {
		return nil, err
	}
	var all []listed
	// This does not follow links.
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			if name == "." {
				return err
			}
			return nil // Better a part than nothing.
		}
		if d.Type().IsRegular() && isComic(name) {
			if info, err := d.Info(); err == nil {
				all = append(all, listed{[]byte(name), info.ModTime()})
			}
		}
		return nil
	})
	return all, err
}

// file opens one of them. The name comes from the reader, which may no longer be
// what it was; root does not let it out of the folder, also not by way of links.
func (p *session) file(i int, name string) (*os.File, error) {
	root, err := p.grantedFolder(i)
	if err != nil {
		return nil, err
	}
	if !isComic(name) {
		return nil, errors.New("this is not a comic")
	}
	// Opening a FIFO would block otherwise.
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		f.Close()
		return nil, errors.New("not a regular file")
	}
	return f, nil
}

func (p *session) grantedFolder(i int) (*os.Root, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if root := p.granted[i]; root != nil {
		return root, nil
	}
	return nil, errors.New("there is no such folder")
}

// sendFile writes data with an open file attached to it.
func sendFile(w io.Writer, data []byte, f *os.File) error {
	c, ok := w.(syscall.Conn)
	if !ok {
		return errors.New("files cannot be sent this way")
	}
	to, err := c.SyscallConn()
	if err != nil {
		return err
	}
	from, err := f.SyscallConn()
	if err != nil {
		return err
	}
	n := 0
	var sent error
	err = from.Control(func(fd uintptr) {
		rights := syscall.UnixRights(int(fd))
		sent = to.Write(func(conn uintptr) bool {
			for {
				if n, err = syscall.SendmsgN(int(conn), data, rights, nil, 0); err != syscall.EINTR {
					return err != syscall.EAGAIN
				}
			}
		})
		if sent == nil {
			sent = err
		}
	})
	if err = errors.Join(err, sent); err == nil && n < len(data) {
		_, err = w.Write(data[n:])
	}
	return err
}

// fileReader reads from a socket, and keeps the files that come with the data.
type fileReader struct {
	conn  syscall.RawConn
	files []*os.File
}

func (r *fileReader) Read(p []byte) (n int, err error) {
	oob := make([]byte, syscall.CmsgSpace(4*4))
	m := 0
	failed := r.conn.Read(func(fd uintptr) bool {
		for {
			if n, m, _, _, err = syscall.Recvmsg(int(fd), p, oob, syscall.MSG_CMSG_CLOEXEC); err != syscall.EINTR {
				return err != syscall.EAGAIN
			}
		}
	})
	if failed != nil || err != nil {
		return 0, errors.Join(failed, err)
	}
	if all, err := syscall.ParseSocketControlMessage(oob[:m]); err == nil {
		for _, c := range all {
			fds, _ := syscall.ParseUnixRights(&c)
			for _, fd := range fds {
				r.files = append(r.files, os.NewFile(uintptr(fd), "comic"))
			}
		}
	}
	if n == 0 && len(p) > 0 {
		return 0, io.EOF
	}
	return n, nil
}

// next returns the file that came with the message just read.
func (r *fileReader) next() *os.File {
	if r == nil || len(r.files) == 0 {
		return nil
	}
	f := r.files[0]
	r.files = r.files[1:]
	return f
}

// outside is how the reader gets at those comics.
type outside struct {
	l     *link
	mu    sync.Mutex
	index map[string]int // of the folders, by their paths without links
}

func (o *outside) add(path string, index int) {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.index[path] = index
}

func (o *outside) Files(root string) ([]comic.Listed, bool, error) {
	o.mu.Lock()
	i, ok := o.index[root]
	o.mu.Unlock()
	if !ok {
		return nil, false, nil
	}
	a, err := o.l.ask(request{Do: doFiles, Index: i})
	all := make([]comic.Listed, len(a.Files))
	for i, f := range a.Files {
		all[i] = comic.Listed{Name: string(f.Name), Added: f.Added}
	}
	return all, true, err
}

func (o *outside) Open(path string) (*os.File, bool, error) {
	at, name := -1, ""
	o.mu.Lock()
	for root, i := range o.index {
		if rest, ok := strings.CutPrefix(path, strings.TrimSuffix(root, "/")+"/"); ok {
			at, name = i, rest
		}
	}
	o.mu.Unlock()
	if at < 0 {
		return nil, false, nil
	}
	a, err := o.l.ask(request{Do: doFile, Index: at, File: []byte(name)})
	if err == nil && a.file == nil {
		err = errors.New("it could not be opened")
	}
	return a.file, true, err
}

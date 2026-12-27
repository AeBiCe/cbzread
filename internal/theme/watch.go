package theme

import (
	"os"
	"syscall"
	"time"
)

// Watch calls changed whenever something in one of the folders may have
// changed. It returns only if that is not possible.
func Watch(changed func(), dirs ...string) error {
	fd, err := syscall.InotifyInit1(syscall.IN_CLOEXEC | syscall.IN_NONBLOCK)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), "inotify")
	defer f.Close()
	var failed error
	watched := 0
	for _, d := range dirs {
		if _, err := syscall.InotifyAddWatch(fd, d, syscall.IN_CREATE|syscall.IN_CLOSE_WRITE|syscall.IN_MOVED_TO); err != nil {
			failed = err
			continue
		}
		watched++
	}
	if watched == 0 {
		return failed
	}
	buf := make([]byte, 64<<10)
	for {
		if _, err := f.Read(buf); err != nil {
			return err
		}
		time.Sleep(150 * time.Millisecond) // More is likely to follow.
		changed()
	}
}

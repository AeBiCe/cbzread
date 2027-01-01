package comic

import (
	"os"
	"sync/atomic"
	"time"
)

// Outside opens comics in folders that this process may not open itself, with the
// help of another process. The paths have no symbolic links.
type Outside interface {
	// Files lists the CBZ files in such a folder. It reports false for others.
	Files(root string) ([]Listed, bool, error)
	// Open opens one of them for reading. It reports false for other files.
	Open(path string) (*os.File, bool, error)
}

// Listed is a file in such a folder.
type Listed struct {
	Name  string // from the folder
	Added time.Time
}

var outside atomic.Pointer[Outside]

// SetOutside is for the whole program.
func SetOutside(o Outside) { outside.Store(&o) }

// openOutside opens a file that way, if it has to be.
func openOutside(name string) (*os.File, bool, error) {
	if o := outside.Load(); o != nil {
		return (*o).Open(name)
	}
	return nil, false, nil
}

func listOutside(root string) ([]Listed, bool, error) {
	if o := outside.Load(); o != nil {
		return (*o).Files(root)
	}
	return nil, false, nil
}

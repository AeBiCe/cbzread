package sandbox

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Older kernels know fewer rights, and refuse the others.
func TestHandled(t *testing.T) {
	for version, bits := range map[int]int{1: 13, 2: 14, 3: 15, 4: 15, 5: 16, 8: 16, versionUnixSockets: 17, 99: 17} {
		if got := handled(version); got != 1<<bits-1 {
			t.Errorf("version %d: %b", version, got)
		}
	}
}

// A program does not start at all if its sandbox cannot be made as asked for.
func TestStartFails(t *testing.T) {
	if Version() == 0 {
		if _, err := Start(exec.Command("true"), Rules{}); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%v", err)
		}
		t.Skip(ErrUnsupported)
	}
	for what, r := range map[string]Rules{
		"a path that is none": {Read: []string{"a\x00b"}},
		"a port that is none": {Ports: []int{1 << 20}},
		"a missing program":   {},
	} {
		if what == "a port that is none" && Version() < versionTCP {
			continue
		}
		if wait, err := Start(exec.Command(filepath.Join(t.TempDir(), "none")), r); err == nil || wait != nil {
			t.Errorf("%s: it started", what)
		}
	}
}

func TestLoader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x")
	os.WriteFile(path, []byte("#!/bin/sh"), 0o700)
	if _, err := Loader(path); err == nil {
		t.Error("a script has a loader")
	}
	// The header of a program without any parts.
	head := make([]byte, 64)
	copy(head, "\x7fELF\x02\x01\x01")
	head[16], head[18], head[20], head[52], head[54], head[58] = 2, 62, 1, 64, 56, 64
	os.WriteFile(path, head, 0o700)
	if l, err := Loader(path); err != nil || l != "" {
		t.Errorf("%q, %v", l, err)
	}
}

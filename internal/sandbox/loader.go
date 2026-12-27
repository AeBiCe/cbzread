package sandbox

import (
	"debug/elf"
	"io"
	"strings"
)

// Loader returns the program that loads the libraries of a program, which has
// to be allowed as well to start that. It is empty if there is none.
func Loader(exe string) (string, error) {
	f, err := elf.Open(exe)
	if err != nil {
		return "", err
	}
	defer f.Close()
	for _, p := range f.Progs {
		if p.Type != elf.PT_INTERP {
			continue
		}
		name, err := io.ReadAll(io.LimitReader(p.Open(), 4096))
		return strings.TrimRight(string(name), "\x00"), err
	}
	return "", nil
}

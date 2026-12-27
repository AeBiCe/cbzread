package theme

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func scheme(name, first string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "system: \"base24\"\nname: %q\nvariant: \"dark\"\n# base00: \"#ffffff\"\npalette:\n  base00: \"#%s\" # ----\n", name, first)
	for i := 1; i < 24; i++ {
		digit := fmt.Sprintf("0%X", i)
		if i > 15 {
			digit = fmt.Sprintf("1%d", i-16)
		}
		fmt.Fprintf(&b, "  base%s: \"#%02x4060\"  # Red  # not #a color\n", digit, i)
	}
	return b.String()
}

func TestParse(t *testing.T) {
	p, err := Parse([]byte(scheme("Night, dark", "0a0b0c")))
	if err != nil || p.Name != "Night, dark" || p.Colors[0] != [3]uint8{10, 11, 12} || p.Colors[15] != [3]uint8{15, 0x40, 0x60} {
		t.Errorf("%+v, %v", p, err)
	}
	old := "scheme: Ocean\r\n"
	for i := range 16 {
		old += fmt.Sprintf("base0%X: \"2b30%02x\"\r\n", i, i)
	}
	if p, err = Parse([]byte(old)); err != nil || p.Name != "Ocean" || p.Colors[10] != [3]uint8{0x2b, 0x30, 10} {
		t.Errorf("old format: %+v, %v", p, err)
	}
	for _, bad := range []string{"", "secret", strings.Replace(old, "base07", "base0", 1), strings.Replace(old, "2b3001", "red", 1)} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestTinty(t *testing.T) {
	dir := t.TempDir()
	tinty := Tinty(dir)
	write := func(name, text string) {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o700)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := tinty.Current(); err == nil {
		t.Error("a scheme without tinty")
	}
	want := func(name string) {
		t.Helper()
		if p, err := tinty.Current(); err != nil || p.Name != name {
			t.Errorf("%+v, %v, want %s", p, err, name)
		}
	}
	write("repos/schemes/base16/one.yaml", scheme("One", "000000"))
	write("scheme-repos/schemes/base24/two.yaml", scheme("Two", "000000"))
	write("scheme-repos/mine/base16/three.yaml", scheme("Three", "000000"))
	write("custom-schemes/base16/four.yaml", scheme("Four", "000000"))
	write("current_scheme", "base16-one\n")
	want("One")

	changes := make(chan bool, 10)
	go Watch(func() { changes <- true }, dir, filepath.Join(dir, "missing"))
	time.Sleep(50 * time.Millisecond)
	// As tinty does it: a new folder takes the place of the old one.
	write("staging/current_scheme", "base24-two")
	os.Rename(filepath.Join(dir, "staging"), filepath.Join(dir, "artifacts"))
	select {
	case <-changes:
	case <-time.After(5 * time.Second):
		t.Error("the change was not noticed")
	}
	want("Two")
	write("artifacts/current_scheme", "base16-three")
	want("Three")
	write("artifacts/current_scheme", "base16-four")
	want("Four")
	for _, bad := range []string{"base16-../../etc/passwd", "../x", "base16-none"} {
		if _, err := tinty.Scheme(bad); err == nil {
			t.Errorf("found %s", bad)
		}
	}
}

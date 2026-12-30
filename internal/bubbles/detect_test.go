//go:build bubbles

package bubbles

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"cbzread/internal/sandbox"
)

// TestMain also is the program that runs in the sandbox.
func TestMain(m *testing.M) {
	if os.Getenv("BUBBLES_TRY") == "" {
		os.Exit(m.Run())
	}
	found, err := Find(context.Background(), drawn(), false)
	fmt.Println(len(found), err)
	status, _ := os.ReadFile("/proc/self/status")
	for line := range strings.Lines(string(status)) {
		if strings.HasPrefix(line, "VmHWM") {
			fmt.Print(line)
		}
	}
}

// drawn is a page with two panels and a speech bubble in each.
func drawn() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 832, 1280))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	parsed, _ := opentype.Parse(gobold.TTF)
	face, _ := opentype.NewFace(parsed, &opentype.FaceOptions{Size: 24, DPI: 72})
	for i := range 2 {
		top := 30 + i*620
		draw.Draw(img, image.Rect(30, top, 802, top+600), image.NewUniform(color.RGBA{70, 110, 150, 255}), image.Point{}, draw.Src)
		cx, cy := 260+i*250, top+140
		for y := -84; y <= 84; y++ {
			for x := -134; x <= 134; x++ {
				if d := float64(x*x)/(134*134) + float64(y*y)/(84*84); d <= 0.95 {
					img.Set(cx+x, cy+y, color.White)
				} else if d <= 1 {
					img.Set(cx+x, cy+y, color.Black)
				}
			}
		}
		for l, s := range []string{"WHERE HAVE", "YOU BEEN", "ALL DAY?"} {
			w := font.Drawer{Dst: img, Src: image.Black, Face: face}
			w.Dot = fixed.P(cx-w.MeasureString(s).Round()/2, cy-20+l*30)
			w.DrawString(s)
		}
	}
	return img
}

func TestFind(t *testing.T) {
	found, err := Find(context.Background(), drawn(), false)
	if err != nil || len(found) != 2 {
		t.Fatalf("found %v, %v", found, err)
	}
	for i, b := range found {
		want := Box{float32(126+i*250) / 832, float32(86+i*620) / 1280, float32(394+i*250) / 832, float32(254+i*620) / 1280}
		if b.shared(want) < 0.8*max(b.area(), want.area()) {
			t.Errorf("found %v, want about %v", b, want)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Find(ctx, drawn(), false); err == nil {
		t.Error("it did not stop")
	}
}

// TestInSandbox makes sure that the library needs nothing special.
func TestInSandbox(t *testing.T) {
	if sandbox.Version() == 0 {
		t.Skip(sandbox.ErrUnsupported)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	r := sandbox.Rules{Exec: []string{exe}, Read: []string{"/nix/store", "/usr", "/lib", "/lib64", "/proc", "/sys", "/dev/null"}}
	if l, err := sandbox.Loader(exe); err == nil && l != "" {
		r.Exec = append(r.Exec, l)
	}
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	cmd.Env = append(os.Environ(), "BUBBLES_TRY=1")
	var out strings.Builder
	cmd.Stdout, cmd.Stderr = &out, os.Stderr
	wait, err := sandbox.Start(cmd, r)
	if err != nil {
		t.Fatal(err)
	}
	if err := wait(); err != nil || !strings.HasPrefix(out.String(), "2 <nil>\n") {
		t.Errorf("%v: %s", err, out.String())
	}
	t.Log(out.String())
}

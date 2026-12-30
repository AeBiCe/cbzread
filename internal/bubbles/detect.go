//go:build bubbles

package bubbles

import (
	"cmp"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
	"sync"

	"github.com/GopherML/onnx"
	"golang.org/x/image/draw"
)

// Available is whether this program was built with the detector.
const Available = true

//go:embed find.onnx
var findModel []byte

//go:embed boxes.onnx
var boxesModel []byte

const (
	side     = 640 // of the square picture that the model looks at
	features = 256
	best     = 300 // places that get a box
	classes  = 3   // a bubble, text in a bubble, other text
	least    = 0.5 // score
)

var load = sync.OnceValues(func() (*detector, error) {
	open := func(data []byte) (*onnx.Session, error) {
		m, err := onnx.LoadBytes(context.Background(), data, onnx.Options{})
		if err != nil {
			return nil, err
		}
		return m.NewSession()
	}
	find, err1 := open(findModel)
	boxes, err2 := open(boxesModel)
	return &detector{find: find, boxes: boxes, anchors: anchors()}, errors.Join(err1, err2)
})

type detector struct {
	mu          sync.Mutex
	find, boxes *onnx.Session
	anchors     []float32
}

// Find finds the bubbles on a page, in reading order. Manga is read from right to
// left. It takes about a second,
// on all processors.
func Find(ctx context.Context, page *image.RGBA, rightToLeft bool) (found []Box, err error) {
	// As with image decoders, a bug should cost one page only.
	defer func() {
		if r := recover(); r != nil {
			found, err = nil, fmt.Errorf("bubble detector failed: %v", r)
		}
	}()
	d, err := load()
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	all, err := d.run(ctx, page)
	if err != nil {
		return nil, err
	}
	return order(page, choose(all), rightToLeft), nil
}

// anchors are the places that the model looks at, in three sizes.
func anchors() []float32 {
	logit := func(p float64) float32 { return float32(math.Log(p / (1 - p))) }
	var a []float32
	for level, n := range []int{side / 8, side / 16, side / 32} {
		size := logit(0.05 * float64(int(1)<<level))
		for y := range n {
			for x := range n {
				a = append(a, logit((float64(x)+0.5)/float64(n)), logit((float64(y)+0.5)/float64(n)), size, size)
			}
		}
	}
	return a
}

func (d *detector) run(ctx context.Context, page *image.RGBA) ([]candidate, error) {
	small := image.NewRGBA(image.Rect(0, 0, side, side))
	draw.BiLinear.Scale(small, small.Bounds(), page, page.Bounds(), draw.Src, nil)
	in := make([]float32, 3*side*side)
	for i := range side * side {
		for c := range 3 {
			in[c*side*side+i] = float32(small.Pix[i*4+c]) / 255
		}
	}
	images, err := onnx.NewFloat32([]int64{1, 3, side, side}, in)
	if err != nil {
		return nil, err
	}
	out, err := outputs(d.find, ctx, map[string]*onnx.Tensor{"images": images}, "linear_7", "layer_norm_2")
	if err != nil {
		return nil, err
	}
	scores, seen := out[0], out[1]
	n := len(d.anchors) / 4
	if len(scores) != n*classes || len(seen) != n*features {
		return nil, errors.New("the bubble model does not fit")
	}
	class := func(i int) int {
		s := scores[i*classes : (i+1)*classes]
		return slices.Index(s, slices.Max(s))
	}
	score := func(i int) float32 { return scores[i*classes+class(i)] }
	top := make([]int, n)
	for i := range top {
		top[i] = i
	}
	slices.SortFunc(top, func(i, j int) int { return cmp.Compare(score(j), score(i)) })
	top = top[:best]
	var what, where []float32
	for _, i := range top {
		what = append(what, seen[i*features:(i+1)*features]...)
		where = append(where, d.anchors[i*4:(i+1)*4]...)
	}
	tWhat, err1 := onnx.NewFloat32([]int64{1, best, features}, what)
	tWhere, err2 := onnx.NewFloat32([]int64{1, best, 4}, where)
	if err := errors.Join(err1, err2); err != nil {
		return nil, err
	}
	out, err = outputs(d.boxes, ctx, map[string]*onnx.Tensor{"gather_1": tWhat, "gather": tWhere}, "sigmoid")
	if err != nil {
		return nil, err
	}
	if len(out[0]) != best*4 {
		return nil, errors.New("the bubble model does not fit")
	}
	var all []candidate
	for k, i := range top {
		s := 1 / (1 + math.Exp(-float64(score(i))))
		if !(s >= least) { // Also if it is not a number.
			continue
		}
		x, y, w, h := out[0][k*4], out[0][k*4+1], out[0][k*4+2]/2, out[0][k*4+3]/2
		b := Box{max(x-w, 0), max(y-h, 0), min(x+w, 1), min(y+h, 1)}
		if b.X1-b.X0 > 0 && b.Y1-b.Y0 > 0 {
			all = append(all, candidate{b, class(i) == 0})
		}
	}
	return all, nil
}

// outputs runs a part of the model.
func outputs(s *onnx.Session, ctx context.Context, in map[string]*onnx.Tensor, names ...string) ([][]float32, error) {
	res, err := s.Run(ctx, in, onnx.RunOptions{Outputs: names})
	if err != nil {
		return nil, err
	}
	var all [][]float32
	for _, r := range res {
		v, err := r.Tensor.Float32Values()
		if err != nil {
			return nil, err
		}
		all = append(all, v)
	}
	return all, nil
}

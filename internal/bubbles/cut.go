//go:build ignore

// cut model.onnx out.onnx in1,in2 out1,out2 : keeps only what is between them.
package main

import (
	"fmt"
	"os"
	"strings"

	pw "google.golang.org/protobuf/encoding/protowire"
)

type field struct {
	n   pw.Number
	b   []byte // value if bytes
	raw []byte
}

func parse(b []byte) (r []field) {
	for len(b) > 0 {
		n, t, k := pw.ConsumeTag(b)
		m := pw.ConsumeFieldValue(n, t, b[k:])
		if k < 0 || m < 0 {
			panic("bad proto")
		}
		f := field{n: n, raw: b[:k+m]}
		if t == pw.BytesType {
			f.b, _ = pw.ConsumeBytes(b[k:])
		}
		r = append(r, f)
		b = b[k+m:]
	}
	return
}
func strs(b []byte, n pw.Number) (r []string) {
	for _, f := range parse(b) {
		if f.n == n {
			r = append(r, string(f.b))
		}
	}
	return
}
func put(b []byte, n pw.Number, v []byte) []byte {
	return pw.AppendBytes(pw.AppendTag(b, n, pw.BytesType), v)
}

func main() {
	d, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	ins, outs := strings.Split(os.Args[3], ","), strings.Split(os.Args[4], ",")
	var out []byte
	for _, m := range parse(d) {
		if m.n != 7 {
			out = append(out, m.raw...)
			continue
		}
		g := parse(m.b)
		prod := map[string]int{}
		info := map[string][]byte{}
		for i, f := range g {
			switch f.n {
			case 1:
				for _, o := range strs(f.b, 2) {
					prod[o] = i
				}
			case 11, 12, 13:
				info[strs(f.b, 1)[0]] = f.b
			}
		}
		stop := map[string]bool{}
		for _, n := range ins {
			stop[n] = true
		}
		keep, seen := map[int]bool{}, map[string]bool{}
		todo := append([]string{}, outs...)
		for len(todo) > 0 {
			n := todo[len(todo)-1]
			todo = todo[:len(todo)-1]
			if n == "" || seen[n] || stop[n] {
				continue
			}
			seen[n] = true
			if i, ok := prod[n]; ok && !keep[i] {
				keep[i] = true
				todo = append(todo, strs(g[i].b, 1)...)
			}
		}
		var ng []byte
		for i, f := range g {
			switch f.n {
			case 1:
				if keep[i] {
					ng = append(ng, f.raw...)
				}
			case 5: // TensorProto name is field 8
				if seen[strs(f.b, 8)[0]] {
					ng = append(ng, f.raw...)
				}
			case 11, 12, 13:
			default:
				ng = append(ng, f.raw...)
			}
		}
		for k, names := range map[pw.Number][]string{11: ins, 12: outs} {
			for _, n := range names {
				v, ok := info[n]
				if !ok {
					fmt.Println("no shape for", n, "- guessing float32")
					v = put(nil, 1, []byte(n))
				}
				ng = put(ng, k, v)
			}
		}
		for n, v := range info {
			if seen[n] && len(outs) > 0 {
				skip := false
				for _, o := range outs {
					skip = skip || o == n
				}
				if !skip {
					ng = put(ng, 13, v)
				}
			}
		}
		out = put(out, 7, ng)
		fmt.Println(len(keep), "nodes kept")
	}
	if err := os.WriteFile(os.Args[2], out, 0o600); err != nil {
		panic(err)
	}
}

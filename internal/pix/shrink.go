package pix

import "image"

// shrink reduces a much too large image to between two and four times the
// wanted size by averaging, which is a lot faster than good scaling. Good
// scaling of the result then looks the same. JPEG images are of this type.
func shrink(src *image.YCbCr, want image.Point) image.Image {
	size := src.Rect.Size()
	k := min(size.X/max(want.X, 1), size.Y/max(want.Y, 1)) / 2
	if k < 2 {
		return src
	}
	w, h := size.X/k, size.Y/k
	dst := image.NewYCbCr(image.Rect(0, 0, w, h), image.YCbCrSubsampleRatio444)
	for y := range h {
		for x := range w {
			var sy, sb, sr int
			for j := y * k; j < (y+1)*k; j++ {
				for i := x * k; i < (x+1)*k; i++ {
					c := src.COffset(src.Rect.Min.X+i, src.Rect.Min.Y+j)
					sy += int(src.Y[src.YOffset(src.Rect.Min.X+i, src.Rect.Min.Y+j)])
					sb += int(src.Cb[c])
					sr += int(src.Cr[c])
				}
			}
			at, n := y*dst.YStride+x, k*k
			dst.Y[at], dst.Cb[at], dst.Cr[at] = uint8((sy+n/2)/n), uint8((sb+n/2)/n), uint8((sr+n/2)/n)
		}
	}
	return dst
}

//go:build !bubbles

package bubbles

import (
	"context"
	"errors"
	"image"
)

// Available is whether this program was built with the detector.
const Available = false

// Find finds the bubbles on a page.
func Find(context.Context, *image.RGBA, bool) ([]Box, error) {
	return nil, errors.New("built without the bubble detector")
}

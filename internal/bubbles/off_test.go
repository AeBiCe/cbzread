//go:build !bubbles

package bubbles

import (
	"context"
	"testing"
)

func TestNotAvailable(t *testing.T) {
	if all, err := Find(context.Background(), nil, false); all != nil || err == nil || Available {
		t.Errorf("%v, %v", all, err)
	}
}

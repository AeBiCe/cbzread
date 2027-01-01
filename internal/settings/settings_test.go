package settings

import "testing"

// Older versions could store this, and must not lose everything else for it.
func TestOldFit(t *testing.T) {
	if err := (Settings{Fit: "height"}).Check(); err != nil {
		t.Error(err)
	}
	if (Settings{Fit: "depth"}).Check() == nil {
		t.Error("that is no fit")
	}
}

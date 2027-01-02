package settings

import "testing"

func TestLimits(t *testing.T) {
	for _, c := range []struct {
		covers, text int
		ok           bool
	}{{0, 100, true}, {MinCoverSize, MinTextSize, true}, {MaxCoverSize, MaxTextSize, true}, {MaxCoverSize + 1, 100, false}, {0, MaxTextSize + 1, false}, {0, MinTextSize - 1, false}} {
		if err := (Settings{CoverSize: &c.covers, TextSize: &c.text}).Check(); (err == nil) != c.ok {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

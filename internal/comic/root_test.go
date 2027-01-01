package comic

import (
	"os"
	"path/filepath"
	"testing"
)

// A comic belongs to the innermost of the folders, also by way of a link, and the
// folders do not share series.
func TestRoots(t *testing.T) {
	dir := t.TempDir()
	outer, inner, link := filepath.Join(dir, "a"), filepath.Join(dir, "a", "b"), filepath.Join(dir, "link")
	// Nothing but the names counts here, so the files need not be comics.
	for _, p := range []string{"a/S/1.cbz", "a/b/S/1.cbz", "a/bc/2.cbz"} {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o700)
		os.WriteFile(filepath.Join(dir, p), nil, 0o600)
	}
	os.Symlink(inner, link)
	got := map[string]string{}
	var all []Entry
	Scan(t.Context(), []string{outer, link}, func(e Entry) {
		rel, _ := filepath.Rel(dir, e.Path)
		got[rel] = e.Root
		all = append(all, e)
	}, func(err error) { t.Error(err) })
	if len(got) != 3 || got["a/S/1.cbz"] != outer || got["a/b/S/1.cbz"] != link || got["a/bc/2.cbz"] != outer {
		t.Errorf("roots %v", got)
	}
	if s := GroupSeries(all); len(s) != 3 {
		t.Errorf("%d series: %+v", len(s), s)
	}
}

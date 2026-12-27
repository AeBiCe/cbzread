package progress

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"cbzread/internal/settings"
)

func TestStore(t *testing.T) {
	p := filepath.Join(t.TempDir(), "new", "progress.json")
	a, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Open(p) // A second window.
	if _, ok := a.Page("x"); ok {
		t.Error("unread comic has a page")
	}
	if err := a.Set("x", 3); err != nil {
		t.Fatal(err)
	}
	if err := b.Set("y", 5); err != nil {
		t.Fatal(err)
	}
	c, err := Open(p)
	x, _ := c.Page("x")
	y, _ := c.Page("y")
	if err != nil || x != 3 || y != 5 {
		t.Errorf("x = %d, y = %d, err = %v", x, y, err)
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", st.Mode())
	}
	if es, _ := os.ReadDir(filepath.Dir(p)); len(es) != 1 {
		t.Errorf("%d files left behind", len(es))
	}
}

func TestRecords(t *testing.T) {
	p := filepath.Join(t.TempDir(), "progress.json")
	// Older versions wrote page numbers, by path.
	os.WriteFile(p, []byte(`{"/a.cbz": 3, "/b.cbz": -2, "cbz:2": {"page": 7, "read": "2026-01-02T03:04:05Z"}}`), 0o600)
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := s.Get("/a.cbz"); !ok || r.Page != 3 || !r.Read.IsZero() {
		t.Errorf("old record %+v", r)
	}
	if r, _ := s.Get("cbz:2"); r.Page != 7 || r.Read.Year() != 2026 {
		t.Errorf("new record %+v", r)
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	other, _ := Open(p)
	check(other.Set("other", 1))
	check(s.Rename(map[string]string{"/a.cbz": "cbz:1", "/b.cbz": "cbz:2", "/none": "cbz:3"}))
	check(s.Set("cbz:4", 4))
	check(s.Finish(map[string]int{"cbz:2": 7, "cbz:5": 9}))
	check(s.Clear("cbz:4", "never seen"))
	again, err := Open(p)
	check(err)
	if len(again.records) != 4 {
		t.Errorf("records %+v", again.records)
	}
	for id, page := range map[string]int{"cbz:1": 3, "cbz:2": 7, "cbz:5": 9, "other": 1} {
		if r, ok := again.Get(id); !ok || r.Page != page {
			t.Errorf("%s: %+v, want page %d", id, r, page)
		}
	}
	if r, _ := again.Get("cbz:2"); r.Read.Year() != 2026 || r.Read.Month() != 1 {
		t.Errorf("finishing again changed the time to %v", r.Read)
	}
	if r, _ := again.Get("cbz:5"); r.Read.IsZero() {
		t.Error("no time")
	}
}

func TestDamagedFileIsKept(t *testing.T) {
	p := filepath.Join(t.TempDir(), "p.json")
	os.WriteFile(p, []byte("{oops"), 0o600)
	s, err := Open(p)
	if err == nil {
		t.Error("no error")
	}
	if err := s.Set("x", 1); err != nil {
		t.Error(err)
	}
	if data, _ := os.ReadFile(p); string(data) != "{oops" {
		t.Errorf("file is now %q", data)
	}
}

func TestView(t *testing.T) {
	p := filepath.Join(t.TempDir(), "new", "progress.json")
	s, _ := Open(p)
	two := 2
	want := View{Settings: settings.Settings{ReadingMode: "webtoon", CoverSize: &two, Pins: []settings.Pin{{Server: "a", Title: "b", Page: "c"}}}}
	other, _ := Open(p)
	if err := s.ChangeView(func(v *View) { *v = want }); err != nil {
		t.Fatal(err)
	}
	// Another window does not undo that.
	if err := other.ChangeView(func(v *View) { v.Theme = "light" }); err != nil {
		t.Fatal(err)
	}
	want.Theme = "light"
	if s, err := Open(p); err != nil || !reflect.DeepEqual(s.View(), want) {
		t.Errorf("view %v, err %v", s.View(), err)
	}
	os.WriteFile(viewPath(p), []byte(`{"webtoon": false, "two_pages": true, "cover_size": 1, "fit": "width"}`), 0o600)
	if s, _ := Open(p); s.View().ReadingMode != "two-pages" || *s.View().CoverSize != 1 || s.View().Fit != "width" {
		t.Errorf("from an older version: %+v", s.View())
	}
	os.WriteFile(viewPath(p), []byte(`{"webtoon": true, "cover_size": "x"}`), 0o600)
	if s, err := Open(p); err != nil || !reflect.DeepEqual(s.View(), View{}) {
		t.Errorf("damaged: view %v, err %v", s.View(), err)
	}
}

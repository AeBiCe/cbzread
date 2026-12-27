package progress

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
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
	want := View{Webtoon: true, CoverSize: 2, Pins: []Pin{{"a", "b", "c"}}}
	if err := s.SetView(want); err != nil {
		t.Fatal(err)
	}
	if s, err := Open(p); err != nil || !reflect.DeepEqual(s.View(), want) {
		t.Errorf("view %v, err %v", s.View(), err)
	}
	os.WriteFile(viewPath(p), []byte(`{"webtoon": true, "cover_size": "x"}`), 0o600)
	if s, err := Open(p); err != nil || !reflect.DeepEqual(s.View(), View{}) {
		t.Errorf("damaged: view %v, err %v", s.View(), err)
	}
}

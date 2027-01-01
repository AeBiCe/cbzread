package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServers(t *testing.T) {
	for _, c := range []struct {
		server  string
		mode    os.FileMode
		wrong   string // part of the error
		address string
	}{
		{`{"name": "K", "url": "https://a/SECRET"}`, 0o600, "", "https://a/SECRET"},
		{`{"name": "K", "url": "https://a/SECRET"}`, 0o644, "chmod 600", ""},
		{`{"name": "K", "url": "https://a/SECRET"}`, 0o640, "chmod 600", ""},
		{`{"name": "K", "url_command": ["printf", "https://a/%s\nuser: x\n", "SECRET"]}`, 0o644, "", "https://a/SECRET"},
		{`{"name": "K", "url_command": ["true"]}`, 0o600, "", ""},
		{`{"name": "K", "url_command": ["false"]}`, 0o600, "", ""},
		{`{"name": "K"}`, 0o600, "needs either", ""},
		{`{"url": "https://a/SECRET"}`, 0o600, "name", ""},
	} {
		name := filepath.Join(t.TempDir(), "config.json")
		os.WriteFile(name, []byte(`{"servers": [`+c.server+`]}`), 0o600)
		os.Chmod(name, c.mode)
		cfg, wrong, err := Load(name)
		if len(wrong) > 0 {
			err = errors.New(wrong[0])
			if len(cfg.Servers) != 0 {
				t.Error("a server was not left out")
			}
		}
		if c.wrong != "" {
			if err == nil || !strings.Contains(err.Error(), c.wrong) || strings.Contains(err.Error(), "SECRET") {
				t.Errorf("%s: %v", c.server, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.server, err)
			continue
		}
		if address, err := cfg.Servers[0].Address(); address != c.address || (err == nil) != (address != "") {
			t.Errorf("%s: %q, %v", c.server, address, err)
		}
	}
}

func TestAdded(t *testing.T) {
	name := AddedPath(filepath.Join(t.TempDir(), "cbzread", "config.json"))
	change := func(f func(*Added) error) {
		t.Helper()
		if err := ChangeAdded(name, f); err != nil {
			t.Fatal(err)
		}
	}
	change(func(a *Added) error {
		a.AddFolder("/a")
		a.AddFolder("/a")
		return a.PutServer("", Server{Name: "K", URL: "https://x/SECRET"})
	})
	change(func(a *Added) error { return a.PutServer("K", Server{Name: "L", URL: "https://y/SECRET"}) })
	change(func(a *Added) error { return a.PutServer("", Server{Name: "M", URLCommand: []string{"x"}}) })
	if err := ChangeAdded(name, func(a *Added) error { return a.PutServer("M", Server{Name: "L", URL: "https://z"}) }); err == nil {
		t.Error("two servers with the same name")
	}
	a, wrong, err := LoadAdded(name)
	if err != nil || len(wrong) != 0 || len(a.Folders) != 1 || len(a.Servers) != 2 || a.Servers[0].Name != "L" || a.Servers[0].URL != "https://y/SECRET" {
		t.Errorf("%+v, %v, %v", a, wrong, err)
	}
	if st, _ := os.Stat(name); st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", st.Mode())
	}
	// Saving must not drop a server that was left out.
	os.Chmod(name, 0o644)
	if err := ChangeAdded(name, func(a *Added) error { return nil }); err == nil {
		t.Error("a file that others can read was changed")
	}
	os.WriteFile(name, []byte("{\n\n\"folders\": [}"), 0o600)
	if err := ChangeAdded(name, func(*Added) error { return nil }); err == nil || !strings.HasPrefix(err.Error(), "line 3") {
		t.Errorf("a broken file: %v", err)
	}
}

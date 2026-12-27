package config

import (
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
		cfg, err := Load(name)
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

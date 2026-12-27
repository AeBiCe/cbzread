package config

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Server is a comic server with an OPDS catalog.
type Server struct {
	Name string `json:"name"`
	// URL is the address of the catalog. It may contain a key, or a user name
	// and password as in https://user:password@host/, so it is a secret.
	URL string `json:"url"`
	// URLCommand is a program and its arguments that prints the URL, for those
	// who keep it in a password manager. No shell is involved.
	URLCommand []string `json:"url_command"`
	// AllowHTTP permits a connection that others on the network can read.
	AllowHTTP bool `json:"allow_http"`
}

func (s Server) check(mode fs.FileMode) error {
	switch {
	case s.Name == "":
		return errors.New(`every server needs a "name"`)
	case (s.URL == "") == (len(s.URLCommand) == 0):
		return fmt.Errorf(`server %q needs either a "url" or a "url_command"`, s.Name)
	case s.URL != "" && mode.Perm()&0o077 != 0:
		return fmt.Errorf(`the "url" of server %q is a secret, but others can read this file; run chmod 600 on it, or use "url_command"`, s.Name)
	}
	return nil
}

// Address returns the server's URL. If a command has to be run for it, that
// may wait for the user to unlock a password manager.
func (s Server) Address() (string, error) {
	if s.URL != "" {
		return s.URL, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.URLCommand[0], s.URLCommand[1:]...)
	cmd.Stderr = os.Stderr
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("url_command failed: %w", err)
	}
	// As with pass, only the first line is the secret itself.
	line, _, _ := bytes.Cut(out, []byte("\n"))
	if address := strings.TrimSpace(string(line)); address != "" {
		return address, nil
	}
	return "", errors.New("url_command printed nothing")
}

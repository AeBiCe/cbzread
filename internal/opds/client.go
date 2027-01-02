// Package opds reads comics from a server that has an OPDS catalog with the
// page streaming extension (OPDS-PSE), such as Kavita, Komga or Codex.
//
// The address of a catalog may contain a key or password. It therefore never
// appears in an error, and requests only ever go to the server itself. What
// the server sends is treated as hostile, like the contents of a CBZ file.
package opds

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"cbzread/internal/comic"
)

const (
	maxFeedBytes = 8 << 20
	maxTransfers = 4 // pages at the same time, and as many covers
	feedTimeout  = 45 * time.Second
	imageTimeout = 2 * time.Minute
)

// Error is a failed request. It is safe to show and log.
type Error struct {
	msg       string
	temporary bool
	status    int // the HTTP status, or 0
}

func (e *Error) Error() string { return e.msg }

// Temporary reports whether trying again may help.
func (e *Error) Temporary() bool { return e.temporary }

// Client talks to one server. It is safe for concurrent use.
type Client struct {
	root *url.URL // without the user name and password
	user *url.Userinfo
	http *http.Client
	// Pages can take long, because Kavita first unpacks the comic. Covers must
	// not wait for that.
	pages, covers chan struct{}

	saveMu sync.Mutex
	saves  []save // waiting, the oldest first
	saving bool
	idle   chan struct{} // closed when saving ends
	// SaveFailed is called when progress could not be saved.
	SaveFailed func(error)
	// Saved is called after each attempt to save progress.
	Saved func()
}

// New returns a client for the catalog at address. Plain HTTP would show the
// key and everything read to the network, so it must be allowed explicitly.
func New(address string, allowHTTP bool) (*Client, error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Host == "" {
		// The error of url.Parse contains the address.
		return nil, errors.New("the server's address is not a valid URL")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !allowHTTP {
			return nil, errors.New(`the server's address starts with http://, which anyone on the network can read; use https://, or set "allow_http": true`)
		}
	default:
		return nil, errors.New("the server's address must start with https://")
	}
	c := &Client{user: u.User, pages: make(chan struct{}, maxTransfers), covers: make(chan struct{}, maxTransfers), SaveFailed: func(error) {}, Saved: func() {}}
	u.User, u.Fragment = nil, ""
	c.root = u
	c.http = &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
			ForceAttemptHTTP2:     true,
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: imageTimeout, // Kavita may unpack a comic first.
			IdleConnTimeout:       90 * time.Second,
			MaxIdleConnsPerHost:   2*maxTransfers + 1,
		},
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if !sameOrigin(r.URL, c.root) {
				return errors.New("it redirects to another server")
			}
			if len(via) >= 5 {
				return errors.New("it redirects too often")
			}
			return nil
		},
	}
	return c, nil
}

// Waiting returns for how many comics progress is still to be saved.
func (c *Client) Waiting() int {
	c.saveMu.Lock()
	defer c.saveMu.Unlock()
	return len(c.saves)
}

// Close waits until progress is saved, but no longer than the given time.
func (c *Client) Close(wait time.Duration) {
	c.saveMu.Lock()
	idle := c.idle
	if !c.saving {
		idle = nil
	}
	c.saveMu.Unlock()
	if idle != nil {
		select {
		case <-idle:
		case <-time.After(wait):
			c.SaveFailed(errors.New("the server did not answer in time"))
		}
	}
	c.http.CloseIdleConnections()
}

func sameOrigin(a, b *url.URL) bool {
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		return map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	return a.Scheme == b.Scheme && strings.EqualFold(a.Hostname(), b.Hostname()) && port(a) == port(b)
}

// open sends a request and returns the response if that is a success.
func (c *Client) open(ctx context.Context, address string) (*http.Response, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, &Error{msg: "the server sent an invalid link"}
	}
	// Links are checked when a feed is read as well. This is what makes sure.
	if !sameOrigin(u, c.root) {
		return nil, &Error{msg: "the link leads to another server"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, &Error{msg: "the server sent an invalid link"}
	}
	req.Header.Set("User-Agent", "cbzread")
	if c.user != nil {
		password, _ := c.user.Password()
		req.SetBasicAuth(c.user.Username(), password)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, c.failed(err)
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	resp.Body.Close()
	switch code := resp.StatusCode; {
	case code == http.StatusUnauthorized || code == http.StatusForbidden:
		return nil, &Error{msg: fmt.Sprintf("the server refused access (HTTP %d); check the key or password in its address", code), status: code}
	default:
		return nil, &Error{
			msg:       fmt.Sprintf("the server answered HTTP %d %s", code, http.StatusText(code)),
			temporary: code >= 500 || code == http.StatusTooManyRequests,
			status:    code,
		}
	}
}

// failed describes a network error without the address, which url.Error has.
func (c *Client) failed(err error) error {
	var ue *url.Error
	for errors.As(err, &ue) {
		err = ue.Err
	}
	if errors.Is(err, context.DeadlineExceeded) {
		err = errors.New("it took too long to answer")
	}
	return &Error{msg: fmt.Sprintf("cannot reach %s: %v", c.root.Host, err), temporary: true}
}

func (c *Client) read(resp *http.Response, limit int64) ([]byte, error) {
	defer resp.Body.Close()
	// This also limits compressed responses, which are already unpacked here.
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, c.failed(err)
	}
	if int64(len(data)) > limit {
		return nil, &Error{msg: "the server sent too much data"}
	}
	return data, nil
}

// document fetches a feed or search description, and says where it came from.
func (c *Client) document(ctx context.Context, address string) ([]byte, *url.URL, error) {
	ctx, cancel := context.WithTimeout(ctx, feedTimeout)
	defer cancel()
	resp, err := c.open(ctx, address)
	if err != nil {
		return nil, nil, err
	}
	data, err := c.read(resp, maxFeedBytes)
	return data, resp.Request.URL, err
}

// Cover fetches a cover.
func (c *Client) Cover(ctx context.Context, address string) ([]byte, error) {
	if strings.HasPrefix(address, embedded) {
		return embeddedImage(address)
	}
	return c.image(ctx, address, c.covers)
}

func (c *Client) image(ctx context.Context, address string, slots chan struct{}) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, imageTimeout)
	defer cancel()
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return nil, c.failed(ctx.Err())
	}
	resp, err := c.open(ctx, address)
	if err != nil {
		return nil, err
	}
	return c.read(resp, comic.MaxPageBytes)
}

type save struct{ book, address string }

// enqueue saves progress in the background. Only the latest position in each
// book matters.
func (c *Client) enqueue(s save) {
	c.saveMu.Lock()
	defer c.saveMu.Unlock()
	for i := range c.saves {
		if c.saves[i].book == s.book {
			c.saves[i] = s
			return
		}
	}
	c.saves = append(c.saves, s)
	if !c.saving {
		c.saving, c.idle = true, make(chan struct{})
		go c.saveAll()
	}
}

func (c *Client) saveAll() {
	for tries := 1; ; tries++ {
		c.saveMu.Lock()
		if len(c.saves) == 0 {
			c.saving = false
			close(c.idle)
			c.saveMu.Unlock()
			return
		}
		s := c.saves[0]
		c.saveMu.Unlock()

		err := c.visit(s.address)

		c.saveMu.Lock()
		newer := c.saves[0] != s
		var e *Error
		again := err != nil && errors.As(err, &e) && e.temporary && tries < 3
		if !newer && !again {
			c.saves = c.saves[1:]
		}
		c.saveMu.Unlock()
		switch {
		case newer || err == nil:
			tries = 0
		case again:
			time.Sleep(time.Duration(tries) * time.Second)
		default:
			tries = 0
			c.SaveFailed(err)
		}
		c.Saved()
	}
}

// visit fetches a page for its effect on the server, not for the image.
func (c *Client) visit(address string) error {
	ctx, cancel := context.WithTimeout(context.Background(), feedTimeout)
	defer cancel()
	resp, err := c.open(ctx, address)
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

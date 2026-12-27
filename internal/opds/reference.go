package opds

import (
	"fmt"
	"net/url"
	"strings"
)

// secrets returns the parts of the catalog's address that may be a key.
func (c *Client) secrets() []string {
	var all []string
	for part := range strings.SplitSeq(c.root.EscapedPath(), "/") {
		if len(part) >= 8 {
			all = append(all, part)
		}
	}
	for part := range strings.SplitSeq(c.root.RawQuery, "&") {
		if _, value, _ := strings.Cut(part, "="); len(value) >= 4 {
			all = append(all, value)
		}
	}
	return all
}

// Reference turns the address of a feed into something that may be stored. It
// has neither the server's name nor the key, so it stays valid if they change.
func (c *Client) Reference(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	ref := u.RequestURI()
	for i, s := range c.secrets() {
		ref = strings.ReplaceAll(ref, s, fmt.Sprintf("{key%d}", i))
	}
	return ref
}

// Address is the reverse of Reference. It returns "" if ref is not valid here.
func (c *Client) Address(ref string) string {
	for i, s := range c.secrets() {
		ref = strings.ReplaceAll(ref, fmt.Sprintf("{key%d}", i), s)
	}
	return resolve(c.root, ref)
}

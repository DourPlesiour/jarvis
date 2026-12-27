package main

import "net/url"

// start is how this copy was started.
type start struct {
	dataDir    string
	minimized  bool
	background bool // Mac: this is the part that keeps running
}

// pathURL escapes a file path for use after file://.
func pathURL(p string) string { return (&url.URL{Path: p}).EscapedPath() }

// Package sameorigin tells a request from an app's own pages from one another
// site made a browser send. The apps have no accounts or sessions (ADR-0008),
// so this is all that stands between their POSTs and a form elsewhere.
package sameorigin

import (
	"net/http"
	"net/url"
)

// Is reports whether r comes from the origin it is sent to. Browsers send
// Sec-Fetch-Site; Origin is the fallback. Without either the answer is no.
func Is(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin":
		return true
	case "":
	default:
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	return err == nil && u.Host == r.Host
}

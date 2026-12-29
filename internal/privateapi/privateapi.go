// Package privateapi is the check every /api/private endpoint shares: the
// caller, n8n, sends the secret (ADR-0008).
package privateapi

import (
	"crypto/subtle"
	"net/http"
)

// Header carries the secret, ENRICHMENT_SECRET.
const Header = "X-Enrichment-Secret"

// Allowed says whether r carries secret, and answers 401 itself when it does
// not. With no secret configured, nobody is allowed.
func Allowed(w http.ResponseWriter, r *http.Request, secret string) bool {
	if secret == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get(Header)), []byte(secret)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return false
	}
	return true
}

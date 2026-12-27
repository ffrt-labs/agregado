package fetch

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"time"
)

const defaultResolveTimeout = 5 * time.Second

// Resolver follows a link once to the address it ends at, reading no body.
// It is for links taken from an email (#288), which anyone can write, so it
// connects only to public addresses, checked at every redirect after the
// name is looked up.
type Resolver struct {
	client    *http.Client
	userAgent string
	allowed   func(netip.Addr) bool
}

// NewResolver builds a Resolver; timeout bounds one link with its redirects.
// Zero values take the defaults.
func NewResolver(timeout time.Duration, userAgent string) *Resolver {
	if timeout <= 0 {
		timeout = defaultResolveTimeout
	}
	if userAgent == "" {
		userAgent = defaultUserAgent
	}
	r := &Resolver{userAgent: userAgent, allowed: publicAddress}
	transport := guardedTransport(timeout, func(a netip.Addr) bool { return r.allowed(a) })
	transport.DisableKeepAlives = true
	r.client = &http.Client{
		Timeout:       timeout,
		Transport:     transport,
		CheckRedirect: limitRedirects,
	}
	return r
}

// Resolve is the address link leads to after its redirects. It fails when
// the end is not a page: gone, broken, or not http(s). A page that refuses
// the request (403, 429) still has its address right.
func (r *Resolver) Resolve(ctx context.Context, link string) (string, error) {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("fetch: %q is not an absolute http(s) URL", link)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return "", fmt.Errorf("fetch: build request: %w", err)
	}
	req.Header.Set("User-Agent", r.userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	resp, err := r.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch: resolve: %w", err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone || resp.StatusCode >= http.StatusInternalServerError {
		return "", fmt.Errorf("fetch: resolve: status %d", resp.StatusCode)
	}
	return resp.Request.URL.String(), nil
}

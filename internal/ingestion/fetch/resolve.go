package fetch

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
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
	dialer := &net.Dialer{Timeout: timeout, Control: func(_, address string, _ syscall.RawConn) error {
		addr, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		if !r.allowed(addr.Addr()) {
			return fmt.Errorf("%s is not a public address", addr.Addr())
		}
		return nil
	}}
	r.client = &http.Client{
		Timeout: timeout,
		// The proxy is still honoured: dev-safe relies on it to keep every
		// request on the machine.
		Transport:     &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: dialer.DialContext, ForceAttemptHTTP2: true, DisableKeepAlives: true},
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

// notPublic are ranges netip has no predicate for: shared address space
// (Tailscale's), benchmarking, protocol assignments, reserved, and the IPv6
// ranges that embed an IPv4 address.
var notPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2002::/16"),
}

func publicAddress(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return false
	}
	for _, p := range notPublic {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

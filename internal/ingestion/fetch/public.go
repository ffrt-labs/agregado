package fetch

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// guardedTransport is http.DefaultTransport connecting only to addresses
// allowed accepts. The check runs on the address being dialled, after the
// name is looked up, so it covers every redirect and a name that points at
// the home network.
//
// The proxy is still honoured: dev-safe relies on it to keep every request on
// the machine. Behind one, only the proxy's own address is checked, so
// production must not set one.
func guardedTransport(timeout time.Duration, allowed func(netip.Addr) bool) *http.Transport {
	dialer := &net.Dialer{Timeout: timeout, Control: func(_, address string, _ syscall.RawConn) error {
		addr, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		if !allowed(addr.Addr()) {
			return fmt.Errorf("%s is not a public address", addr.Addr())
		}
		return nil
	}}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = dialer.DialContext
	return transport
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

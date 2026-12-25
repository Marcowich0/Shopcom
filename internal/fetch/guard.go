package fetch

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// nonPublic lists the IPv4 ranges that are not ordinary internet hosts, from the
// IANA special-purpose registry.
var nonPublic = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // this network
	netip.MustParsePrefix("10.0.0.0/8"),      // private
	netip.MustParsePrefix("100.64.0.0/10"),   // carrier-grade NAT, also Tailscale
	netip.MustParsePrefix("127.0.0.0/8"),     // loopback
	netip.MustParsePrefix("169.254.0.0/16"),  // link-local, cloud metadata
	netip.MustParsePrefix("172.16.0.0/12"),   // private
	netip.MustParsePrefix("192.0.0.0/24"),    // protocol assignments
	netip.MustParsePrefix("192.0.2.0/24"),    // documentation
	netip.MustParsePrefix("192.88.99.0/24"),  // 6to4 relay
	netip.MustParsePrefix("192.168.0.0/16"),  // private
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
	netip.MustParsePrefix("198.51.100.0/24"), // documentation
	netip.MustParsePrefix("203.0.113.0/24"),  // documentation
	netip.MustParsePrefix("224.0.0.0/4"),     // multicast
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved, broadcast
}

// checkIP refuses every address that is not a public IPv4 host.
//
// All IPv6 is refused. Devices at home often have globally routable IPv6
// addresses, which no list of ranges can tell apart from a shop, and IPv6 has many
// ways to embed a private IPv4 address. Shops are all reachable over IPv4.
func checkIP(ip netip.Addr) error {
	if !ip.Is4() {
		return fmt.Errorf("%w: %s is not a public IPv4 address", ErrForbidden, ip)
	}
	for _, p := range nonPublic {
		if p.Contains(ip) {
			return fmt.Errorf("%w: %s is not a public address", ErrForbidden, ip)
		}
	}
	return nil
}

// checkURL refuses links that cannot be a shop page before anything is sent. The
// address behind the name is checked later, when connecting.
func checkURL(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("%w: only http and https links work", ErrForbidden)
	}
	if u.User != nil {
		return fmt.Errorf("%w: the link contains a user name", ErrForbidden)
	}
	if u.Hostname() == "" {
		return fmt.Errorf("%w: the link has no host", ErrForbidden)
	}
	if p := u.Port(); p != "" && p != "80" && p != "443" {
		return fmt.Errorf("%w: port %s", ErrForbidden, p)
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil {
		return checkIP(ip)
	}
	return nil
}

// controlDial runs after the name is resolved and before connecting, on the exact
// address the socket will use. A name that resolves differently the second time
// (DNS rebinding) is therefore still caught.
func controlDial(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrForbidden, address)
	}
	if ap.Port() != 80 && ap.Port() != 443 {
		return fmt.Errorf("%w: port %d", ErrForbidden, ap.Port())
	}
	return checkIP(ap.Addr())
}

// newTransport returns the transport used in production. It has no proxy, not even
// from the environment, since a proxy would connect on our behalf unchecked.
func newTransport() *http.Transport {
	d := &net.Dialer{Timeout: 10 * time.Second, Control: controlDial}
	return &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
			return d.DialContext(ctx, "tcp4", address)
		},
		ForceAttemptHTTP2:      true,
		TLSHandshakeTimeout:    10 * time.Second,
		ResponseHeaderTimeout:  30 * time.Second,
		IdleConnTimeout:        60 * time.Second,
		MaxIdleConns:           20,
		MaxConnsPerHost:        2,
		MaxResponseHeaderBytes: 256 << 10,
	}
}

// sameServer maps the other names of a shop to one.
var sameServer = map[string]string{"csmegastore.dk": "computersalg.dk"}

// paceKey names the server a URL belongs to. www.shop.dk and shop.dk share one.
func paceKey(u *url.URL) string {
	h := strings.TrimPrefix(strings.TrimSuffix(strings.ToLower(u.Hostname()), "."), "www.")
	if s, ok := sameServer[h]; ok {
		return s
	}
	return h
}

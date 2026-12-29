package httputil

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"syscall"
	"time"
)

// notPublic lists what the IANA special-purpose registries reserve; of IPv6 only
// 2000::/3 is handed out at all.
var notPublic = prefixes("0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
	"192.0.0.0/24", "192.0.2.0/24", "192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/3",
	"2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20")

var (
	publicIPv6 = netip.MustParsePrefix("2000::/3")
	// nat64 is how an IPv6-only network reaches IPv4; the last four bytes are the real address.
	nat64 = netip.MustParsePrefix("64:ff9b::/96")
)

// ErrNotPublic is why PublicAddress refuses an address.
var ErrNotPublic = errors.New("the address is private, local or reserved")

func prefixes(all ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(all))
	for i, p := range all {
		out[i] = netip.MustParsePrefix(p)
	}
	return out
}

// PublicAddress refuses an address that is not on the public internet.
func PublicAddress(ip net.IP) error {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return ErrNotPublic
	}
	addr = addr.Unmap()
	if nat64.Contains(addr) {
		b := addr.As16()
		addr = netip.AddrFrom4([4]byte(b[12:]))
	}
	if (addr.Is6() && !publicIPv6.Contains(addr)) ||
		slices.ContainsFunc(notPublic, func(p netip.Prefix) bool { return p.Contains(addr) }) {
		return ErrNotPublic
	}
	return nil
}

// TransportTo connects only to addresses allow accepts. The check sits on the
// address being dialled, so a name that resolves differently after the save, or
// between a lookup and the connection, does not get past it. No proxy: it would
// do the lookup out of reach of the check.
func TransportTo(allow func(net.IP) error) *http.Transport {
	dialer := &net.Dialer{Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		return allow(net.ParseIP(host))
	}}
	return &http.Transport{DialContext: dialer.DialContext, ForceAttemptHTTP2: true, IdleConnTimeout: time.Minute}
}

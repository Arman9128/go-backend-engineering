package httpapi

import (
	"fmt"
	"net/http"
	"net/netip"
	"strings"
)

// TrustedProxies lists the proxies whose X-Forwarded-For header is believed.
// The zero value trusts no one: the client address is always the address
// of the TCP peer.
type TrustedProxies struct {
	prefixes []netip.Prefix
}

// ParseTrustedProxies parses a comma-separated list of IP addresses and
// CIDR prefixes, such as "10.0.0.0/8, 192.168.1.10". An empty value trusts
// no one.
func ParseTrustedProxies(value string) (TrustedProxies, error) {
	var proxies TrustedProxies

	for _, item := range strings.Split(value, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}

		if strings.Contains(item, "/") {
			prefix, err := netip.ParsePrefix(item)
			if err != nil {
				return TrustedProxies{}, fmt.Errorf("invalid trusted proxy %q: %w", item, err)
			}
			proxies.prefixes = append(proxies.prefixes, prefix.Masked())
			continue
		}

		addr, err := netip.ParseAddr(item)
		if err != nil {
			return TrustedProxies{}, fmt.Errorf("invalid trusted proxy %q: %w", item, err)
		}
		addr = addr.Unmap()
		proxies.prefixes = append(proxies.prefixes, netip.PrefixFrom(addr, addr.BitLen()))
	}

	return proxies, nil
}

func (p TrustedProxies) trusts(addr netip.Addr) bool {
	for _, prefix := range p.prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// ClientIP returns the address of the client that sent the request.
//
// When the TCP peer is a trusted proxy, X-Forwarded-For is read from right
// to left, skipping trusted proxies, and the first address that is not a
// trusted proxy is the client. Entries further left were written by the
// client itself and cannot be trusted, so they are never used once an
// untrusted address is found. ok is false when the peer address cannot be
// parsed.
func (p TrustedProxies) ClientIP(r *http.Request) (addr netip.Addr, ok bool) {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}, false
	}
	client := peer.Addr().Unmap()

	if !p.trusts(client) {
		return client, true
	}

	hops := forwardedFor(r)
	for i := len(hops) - 1; i >= 0; i-- {
		hop, err := netip.ParseAddr(hops[i])
		if err != nil {
			// A malformed entry ends the chain we can trust.
			return client, true
		}
		client = hop.Unmap()
		if !p.trusts(client) {
			return client, true
		}
	}

	return client, true
}

// forwardedFor returns the X-Forwarded-For entries in order, across all
// header lines.
func forwardedFor(r *http.Request) []string {
	var hops []string
	for _, line := range r.Header.Values("X-Forwarded-For") {
		for _, hop := range strings.Split(line, ",") {
			if hop = strings.TrimSpace(hop); hop != "" {
				hops = append(hops, hop)
			}
		}
	}
	return hops
}

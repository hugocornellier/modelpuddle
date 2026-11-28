package gateway

import (
	"net"
	"net/http"
	"strings"
)

// clientKey names the client a request is limited as: its API key if it sent
// one, otherwise its IP address.
func (g *Gateway) clientKey(r *http.Request) string {
	if key := strings.TrimSpace(r.Header.Get(g.keyHeader)); key != "" {
		return "key:" + key
	}
	return "ip:" + g.clientIP(r)
}

// clientIP is the address of the peer, or, when the peer is a trusted proxy,
// the right-most X-Forwarded-For entry that is not itself a trusted proxy.
// Entries left of an untrusted hop could have been written by anyone.
func (g *Gateway) clientIP(r *http.Request) string {
	peer := hostOnly(r.RemoteAddr)
	if !g.trusted(peer) {
		return peer
	}
	var hops []string
	for _, h := range r.Header.Values("X-Forwarded-For") {
		for _, part := range strings.Split(h, ",") {
			if part = strings.TrimSpace(part); part != "" {
				hops = append(hops, part)
			}
		}
	}
	client := peer
	for i := len(hops) - 1; i >= 0; i-- {
		ip := net.ParseIP(hostOnly(hops[i]))
		if ip == nil {
			// A garbled entry ends the chain we can believe.
			break
		}
		client = ip.String()
		if !g.trusted(client) {
			break
		}
	}
	return client
}

func (g *Gateway) trusted(addr string) bool {
	ip := net.ParseIP(addr)
	if ip == nil {
		return false
	}
	for _, n := range g.proxies {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// hostOnly strips a port, and the brackets of an IPv6 literal, from addr.
func hostOnly(addr string) string {
	if host, _, err := net.SplitHostPort(addr); err == nil {
		return host
	}
	return strings.Trim(addr, "[]")
}

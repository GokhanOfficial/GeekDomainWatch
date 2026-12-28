package ssrf

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

var ErrBlocked = errors.New("blocked")
var excluded []netip.Prefix

func init() {
	for _, s := range strings.Fields("0.0.0.0/8 100.64.0.0/10 192.0.0.0/24 192.0.2.0/24 192.31.196.0/24 192.52.193.0/24 192.88.99.0/24 192.175.48.0/24 198.18.0.0/15 198.51.100.0/24 203.0.113.0/24 240.0.0.0/4 2001::/23 2001:db8::/32 2002::/16 2620:4f:8000::/48 3fff::/20") {
		excluded = append(excluded, netip.MustParsePrefix(s))
	}
}

func Public(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() || a.Zone() != "" || a.Is6() && a.As16()[0]>>5 != 1 {
		return false
	}
	for _, p := range excluded {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

type DialFunc func(context.Context, string, string) (net.Conn, error)

func DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, e := net.SplitHostPort(addr)
	if e != nil {
		return nil, e
	}
	ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if e != nil {
		return nil, e
	}
	return connect(ctx, network, port, ips, (&net.Dialer{}).DialContext)
}

// Resolve returns the addresses of host, or ErrBlocked if any is not public.
// Dial the results through DialContext to keep them pinned.
func Resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if e != nil {
		return nil, e
	}
	for i, a := range ips {
		if !Public(a) {
			return nil, ErrBlocked
		}
		ips[i] = a.Unmap()
	}
	return ips, nil
}

// Validate every DNS answer before dialing pinned addresses. Alternate families.
func connect(ctx context.Context, n, p string, ips []netip.Addr, dial DialFunc) (net.Conn, error) {
	var families [2][]netip.Addr
	for _, a := range ips {
		if !Public(a) {
			return nil, ErrBlocked
		}
		i := 0
		if a.Unmap().Is4() != ips[0].Unmap().Is4() {
			i = 1
		}
		families[i] = append(families[i], a.Unmap())
	}
	var last error = &net.DNSError{Err: "no addresses"}
	for i := 0; i < max(len(families[0]), len(families[1])); i++ {
		for gIdx, group := range families {
			if i >= len(group) {
				continue
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			budget := 4 * time.Second
			if deadline, ok := ctx.Deadline(); ok && gIdx == 0 && i == 0 && len(families[1]) > 0 {
				budget = min(budget, time.Until(deadline)/2)
			}
			sub, cancel := context.WithTimeout(ctx, budget)
			c, e := dial(sub, n, net.JoinHostPort(group[i].String(), p))
			cancel()
			if e == nil {
				return c, nil
			}
			last = e
		}
	}
	return nil, last
}

func Client() *http.Client {
	return &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DialContext: DialContext, MaxResponseHeaderBytes: 1 << 16, IdleConnTimeout: 30 * time.Second}, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 5 || r.URL.User != nil || (r.URL.Scheme != "https" && r.URL.Scheme != "http") {
			return ErrBlocked
		}
		return nil
	}}
}

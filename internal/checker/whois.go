package checker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/domain"
	"golang.org/x/net/publicsuffix"
)

// maxWHOISAddresses bounds how many addresses of one server a query may reach.
const maxWHOISAddresses = 3

const (
	ianaWHOIS = "whois.iana.org"

	registryTTL   = 24 * time.Hour
	registryRetry = 5 * time.Minute
	// Includes the queue: after a start many TLDs ask the one IANA server, and
	// lookup spaces them out. Each exchange has its own, shorter deadlines.
	registryTimeout = time.Minute
)

// exchangeHost queries a server and, if it hangs up without a single byte,
// its other addresses. HKIRC publishes one that resets every connection. A
// reply that stays empty is a broken service, not a record without a date.
func (c *Checker) exchangeHost(ctx context.Context, host, q string) (string, error) {
	s, e := c.exchangeFailover(ctx, host, q)
	if e == nil && strings.TrimSpace(s) == "" {
		return "", io.ErrUnexpectedEOF
	}
	return s, e
}

func (c *Checker) exchangeFailover(ctx context.Context, host, q string) (string, error) {
	s, peer, e := c.exchangeAddr(ctx, host, q)
	if !peer.connected || !hungUp(s, e) || ctx.Err() != nil {
		return s, e
	}
	// Dialing the validated addresses instead of the name keeps a changed DNS
	// answer from redirecting the query; the dialer checks them once more.
	addrs, resolveErr := c.resolve(ctx, host)
	if resolveErr != nil {
		return s, e
	}
	for _, a := range alternatives(addrs, peer.addr) {
		if other, _, otherErr := c.exchangeAddr(ctx, a.String(), q); otherErr == nil && other != "" {
			return other, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	return s, e
}

// hungUp reports a connection closed or reset before any data arrived.
func hungUp(s string, e error) bool {
	var n net.Error
	return s == "" && !errors.Is(e, errLimit) && !(errors.As(e, &n) && n.Timeout())
}

// alternatives puts the family that just connected first: the other one may
// not be routed at all.
func alternatives(addrs []netip.Addr, used netip.Addr) []netip.Addr {
	var same, other []netip.Addr
	for _, a := range addrs {
		a = a.Unmap()
		if a == used || slices.Contains(same, a) || slices.Contains(other, a) {
			continue
		}
		if a.Is4() == used.Is4() {
			same = append(same, a)
		} else {
			other = append(other, a)
		}
	}
	same = append(same, other...)
	return same[:min(len(same), maxWHOISAddresses-1)]
}

type whoisPeer struct {
	connected bool
	addr      netip.Addr
}

func (c *Checker) exchangeAddr(ctx context.Context, host, q string) (string, whoisPeer, error) {
	connect, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, e := c.dial(connect, "tcp", net.JoinHostPort(host, "43"))
	if e != nil {
		return "", whoisPeer{}, e
	}
	peer := whoisPeer{connected: true}
	if a, e := netip.ParseAddrPort(conn.RemoteAddr().String()); e == nil {
		peer.addr = a.Addr().Unmap()
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	s, e := exchange(conn, q, 8*time.Second)
	if e != nil && ctx.Err() != nil {
		e = ctx.Err() // instead of the closed connection it caused
	}
	return s, peer, e
}

func exchange(conn net.Conn, q string, timeout time.Duration) (string, error) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(timeout))
	if _, e := fmt.Fprintf(conn, "%s\r\n", q); e != nil {
		return "", e
	}
	b, e := read(conn, 256<<10)
	return string(b), e
}

func fields(s string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		// Support bracketed WHOIS fields like JPRS "[Expires on] 2027/05/31"
		if strings.HasPrefix(trimmed, "[") {
			if end := strings.IndexByte(trimmed, ']'); end > 1 {
				k := label(trimmed[1:end])
				v := strings.TrimSpace(strings.TrimPrefix(trimmed[end+1:], ":"))
				if k != "" && v != "" && out[k] == "" {
					out[k] = v
				}
				continue
			}
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = label(k)
		if out[k] == "" {
			out[k] = strings.TrimSpace(v)
		}
	}
	return out
}

func referral(s string, keys ...string) string {
	v := fields(s)
	for _, key := range keys {
		if h, e := domain.Host(strings.TrimPrefix(v[key], "whois://")); e == nil {
			return h
		}
	}
	return ""
}

func (c *Checker) resolveRegistry(ctx context.Context, tld string) (string, error) {
	c.mu.Lock()
	v := c.servers[tld]
	c.mu.Unlock()
	if !time.Now().Before(v.until) {
		s, e := c.query(ctx, ianaWHOIS, tld)
		h := referral(s, "whois", "refer")
		if f := fields(s); e == nil && h == "" && !strings.EqualFold(f["domain"], tld) && !strings.EqualFold(f["domain-ace"], tld) {
			// Only a record of the TLD proves that it has no WHOIS service. For
			// IDN TLDs "domain" holds the Unicode form.
			e = io.ErrUnexpectedEOF
		}
		switch {
		case e == nil:
			v = record{host: h, missing: h == "", until: time.Now().Add(registryTTL)}
		case v.host != "" || v.missing:
			// Servers rarely move, so the old answer beats none.
			v.until = time.Now().Add(registryRetry)
		default:
			return "", e
		}
		c.mu.Lock()
		c.servers[tld] = v
		c.mu.Unlock()
	}
	if v.missing {
		return "", errNoWHOIS
	}
	return v.host, nil
}

// specialWHOIS maps second-level registries whose parent TLD WHOIS does not
// serve them: privately run zones with real expiry dates, .ac.uk and .za, for
// which IANA lists no WHOIS server at all.
var specialWHOIS = map[string]string{
	"co.za":   "coza-whois.registry.net.za",
	"net.za":  "net-whois.registry.net.za",
	"org.za":  "org-whois.registry.net.za",
	"web.za":  "web-whois.registry.net.za",
	"ac.uk":   "whois.ja.net",
	"it.com":  "whois.it.com",
	"pp.ua":   "whois.pp.ua",
	"ae.org":  "whois.centralnic.com",
	"com.de":  "whois.centralnic.com",
	"com.se":  "whois.centralnic.com",
	"uk.com":  "whois.centralnic.com",
	"us.com":  "whois.centralnic.com",
	"eu.com":  "whois.centralnic.com",
	"de.com":  "whois.centralnic.com",
	"co.com":  "whois.centralnic.com",
	"za.com":  "whois.centralnic.com",
	"uk.net":  "whois.centralnic.com",
	"gb.net":  "whois.centralnic.com",
	"us.org":  "whois.centralnic.com",
	"se.net":  "whois.centralnic.com",
	"ru.com":  "whois.centralnic.com",
	"jpn.com": "whois.centralnic.com",
	"cn.com":  "whois.centralnic.com",
	"br.com":  "whois.centralnic.com",
	"sa.com":  "whois.centralnic.com",
	"gr.com":  "whois.centralnic.com",
	"hu.net":  "whois.centralnic.com",
	"in.net":  "whois.centralnic.com",
	"jp.net":  "whois.centralnic.com",
	"mex.com": "whois.centralnic.com",
	"no.com":  "whois.centralnic.com",
	"qc.com":  "whois.centralnic.com",
	"uy.com":  "whois.centralnic.com",
}

func zoneWHOIS(d string) string {
	_, zone, _ := strings.Cut(d, ".")
	return specialWHOIS[zone]
}

func isNoExpiryPrivateZone(d string) bool {
	if zoneWHOIS(d) != "" {
		return false
	}
	_, icann := publicsuffix.PublicSuffix(d)
	return !icann
}

func (c *Checker) whois(ctx context.Context, d string) Result {
	r, _ := c.registryWHOIS(ctx, d)
	return r
}

// registryWHOIS also reports whether the TLD has a WHOIS service at all.
func (c *Checker) registryWHOIS(ctx context.Context, d string) (Result, bool) {
	var e error
	host := zoneWHOIS(d)
	if host == "" {
		// The parent registry cannot report expiry for these private suffixes.
		if isNoExpiryPrivateZone(d) {
			return Result{Source: SourcePSL}, true
		}
		host, e = c.registry(ctx, tld(d))
		if e != nil {
			return failed(e), !errors.Is(e, errNoWHOIS)
		}
	}
	q := d
	switch host {
	case "whois.jprs.jp":
		q = d + "/e"
	case "whois.denic.de":
		q = "-T dn,ace " + d // IDNs are only found in ACE form with this flag
	}
	s, e := c.query(ctx, host, q)
	if e != nil {
		return failed(e), true
	}
	r := parseRecord(s, d)
	r.Registrar = c.registrarOrg(ctx, host, r.Registrar)
	if r.Code != "no_expiry" {
		return r, true
	}
	next := referral(s, "registrar whois server", "whois server", "refer")
	if next == "" || next == host {
		return r, true
	}
	s, e = c.query(ctx, next, d)
	if e != nil {
		final := failed(e)
		final.Registrar = r.Registrar
		return final, true
	}
	final := parseRecord(s, d)
	if final.Registrar == "" {
		final.Registrar = r.Registrar
	}
	return final, true
}

// trabisRegistrar reads the organization from the "** Registrar:" section of
// .tr WHOIS replies. Other sections, such as the registrant, may carry the same
// key, so the lookup stops at the next "**" header.
func trabisRegistrar(s string) string {
	inside := false
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if header, ok := strings.CutPrefix(line, "**"); ok {
			inside = strings.EqualFold(strings.TrimSpace(header), "registrar:")
			continue
		}
		if !inside {
			continue
		}
		k, v, _ := strings.Cut(line, ":")
		if v = strings.TrimSpace(v); v != "" && strings.EqualFold(strings.TrimSpace(k), "organization name") {
			return v
		}
	}
	return ""
}

func parseWHOIS(s string) Result { return parseRecord(s, "") }

func date(v string) (time.Time, bool) {
	v = strings.Trim(strings.TrimSpace(v), " .")
	if v == "" {
		return time.Time{}, false
	}
	for _, zone := range []string{" UTC", " GMT", " (GMT+0:00)"} {
		v = strings.TrimSpace(strings.TrimSuffix(v, zone))
	}
	for _, layout := range []string{
		time.RFC3339,
		"2006-01-02T15:04:05-0700",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05Z",
		"2006-01-02 15:04:05 -0700",
		"2006-01-02 15:04:05",
		"2006.01.02 15:04:05",
		"2006/01/02 15:04:05",
		"02.01.2006 15:04:05",
		"2.1.2006 15:04:05",
		"02-Jan-2006 15:04:05",
		"2006-Jan-02",
		"2006-01-02",
		"2006.01.02",
		"02.01.2006",
		"2.1.2006",
		"02-Jan-2006",
		"2006/01/02",
		"02 Jan 2006",
		"20060102",
		"2006. 01. 02",
		"January 2 2006",
		"2006-01-02 15:04:05-07",
		time.RFC1123,
	} {
		if dt, e := time.Parse(layout, v); e == nil {
			return dt, true
		}
	}
	return time.Time{}, false
}

package checker

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/domain"
)

func (c *Checker) exchangeHost(ctx context.Context, host, q string) (string, error) {
	connect, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, e := c.dial(connect, "tcp", net.JoinHostPort(host, "43"))
	if e != nil {
		return "", e
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	return exchange(conn, q, 8*time.Second)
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
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.Trim(strings.ToLower(k), " .\t*")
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
	if time.Now().Before(v.until) {
		return v.host, nil
	}
	s, e := c.query(ctx, "whois.iana.org", tld)
	if e != nil {
		return "", e
	}
	h := referral(s, "whois", "refer")
	if h == "" {
		return "", errLimit
	}
	c.mu.Lock()
	c.servers[tld] = record{h, time.Now().Add(24 * time.Hour)}
	c.mu.Unlock()
	return h, nil
}

func (c *Checker) whois(ctx context.Context, d string) Result {
	host, e := c.registry(ctx, d[strings.LastIndexByte(d, '.')+1:])
	if e != nil {
		return Result{Code: classify(e, "network")}
	}
	s, e := c.query(ctx, host, d)
	if e != nil {
		return Result{Code: classify(e, "network")}
	}
	r := parseWHOIS(s)
	if r.Code != "no_expiry" {
		return r
	}
	next := referral(s, "registrar whois server", "whois server", "refer")
	if next == "" || next == host {
		return r
	}
	s, e = c.query(ctx, next, d)
	if e != nil {
		return Result{Code: classify(e, "network")}
	}
	final := parseWHOIS(s)
	if final.Registrar == "" {
		final.Registrar = r.Registrar
	}
	return final
}

func parseWHOIS(s string) Result {
	lower := strings.ToLower(s)
	f := fields(s)
	r := Result{Registrar: f["registrar"], Code: "no_expiry"}
	for _, k := range []string{"registry expiry date", "registrar registration expiration date", "expiration date", "expiry date", "expires on", "paid-till", "expires", "expiration time", "expire date", "domain expiration date", "expiry", "expiration", "valid until", "renewal date", "expire"} {
		if dt, ok := date(f[k]); ok {
			r.Expiry = dt.Unix()
			r.Code = ""
			return r
		}
	}
	// A policy footer mentioning rate limits does not invalidate a complete record.
	for _, v := range []string{"limit exceeded", "query rate", "too many requests", "try again later", "rate limit"} {
		if strings.Contains(lower, v) {
			return Result{Code: "rate_limited"}
		}
	}
	for _, v := range []string{"no match", "not found", "no entries found", "no data found", "no object found", "domain available", "status: free"} {
		if strings.Contains(lower, v) {
			r.Code = "not_found"
			break
		}
	}
	return r
}

func date(v string) (time.Time, bool) {
	v = strings.Trim(strings.TrimSpace(v), " .")
	if v == "" {
		return time.Time{}, false
	}
	v = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(v, " UTC"), " GMT"))
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05 -0700", "2006-01-02 15:04:05", "2006.01.02 15:04:05", "02.01.2006 15:04:05", "2006-Jan-02", "2006-01-02", "2006.01.02", "02.01.2006", "02-Jan-2006", "2006/01/02", "02 Jan 2006", time.RFC1123} {
		if dt, e := time.Parse(layout, v); e == nil {
			return dt, true
		}
	}
	return time.Time{}, false
}

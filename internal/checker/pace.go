package checker

import (
	"context"
	"errors"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type BackoffStore interface {
	Meta(string) string
	SetMeta(string, string) error
}

func NewWithBackoff(store BackoffStore) *Checker {
	c := New()
	c.backoff = store
	return c
}

type gate struct {
	loaded        bool
	lock          chan struct{}
	next, blocked time.Time
	users         int
}

var rateLimited = errors.New("rate_limited")

// whoisInterval lists registries that ask for more than the usual pause.
var whoisInterval = map[string]time.Duration{
	"whois.hkirc.hk": 11 * time.Second, // "at least 10-second"
}

var intervalRule = regexp.MustCompile(`(?i)maintain\s+at\s+least\s+(?:an?\s+)?(\d{1,2})[\s-]*sec`)

// intervalNotice returns the pause demanded by a reply that only complains
// about the pace of queries, as opposed to an exhausted quota.
func intervalNotice(s string) time.Duration {
	m := intervalRule.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return time.Duration(n+1) * time.Second
}

// Serialize requests to a given WHOIS service, including referrals. Different
// registries remain independent. Cancellation must interrupt both waits.
func (c *Checker) lookup(ctx context.Context, host, q string) (string, error) {
	c.mu.Lock()
	if c.gates == nil {
		c.gates = make(map[string]*gate)
	}
	if time.Now().After(c.clean) {
		for h, g := range c.gates {
			if g.users == 0 && time.Now().After(g.next) && time.Now().After(g.blocked) {
				delete(c.gates, h)
			}
		}
		c.clean = time.Now().Add(time.Hour)
	}
	g := c.gates[host]
	if g == nil {
		g = &gate{lock: make(chan struct{}, 1)}
		c.gates[host] = g
	}
	g.users++
	c.mu.Unlock()
	defer func() { c.mu.Lock(); g.users--; c.mu.Unlock() }()
	select {
	case g.lock <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	defer func() { <-g.lock }()
	key := "whois_until:" + host
	if !g.loaded && c.backoff != nil {
		until, _ := strconv.ParseInt(c.backoff.Meta(key), 10, 64)
		g.blocked = time.Unix(until, 0)
		g.loaded = true
	}
	if time.Now().Before(g.blocked) {
		return "", rateLimited
	}
	interval := max(2*time.Second, whoisInterval[host])
	name, _, _ := strings.Cut(q, "/")
	for attempt := 0; ; attempt++ {
		if wait := time.Until(g.next); wait > 0 {
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		s, e := c.exchangeHost(ctx, host, q)
		// Counted from the end: a failover may have sent the query late.
		g.next = time.Now().Add(interval)
		if e != nil || parseRecord(s, name).Code != "rate_limited" {
			return s, e
		}
		// Callers postpone a limited check for hours, so honor a short pause
		// here and ask once more.
		if pause := intervalNotice(s); pause > 0 {
			g.next = time.Now().Add(max(interval, pause))
			if attempt == 0 {
				continue
			}
			return "", rateLimited
		}
		g.blocked = time.Now().Add(12 * time.Hour)
		if c.backoff != nil && c.backoff.SetMeta(key, strconv.FormatInt(g.blocked.Unix(), 10)) != nil {
			slog.Error("could not persist WHOIS cooldown")
		}
		return "", rateLimited
	}
}

func (c *Checker) registry(ctx context.Context, tld string) (string, error) {
	return await(ctx, &c.discovery, tld, 10*time.Second, func(ctx context.Context) (string, error) {
		return c.resolveRegistry(ctx, tld)
	})
}

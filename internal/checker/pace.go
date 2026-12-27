package checker

import (
	"context"
	"errors"
	"log/slog"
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
	if wait := time.Until(g.next); wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	g.next = time.Now().Add(2 * time.Second)
	s, e := c.exchangeHost(ctx, host, q)
	name, _, _ := strings.Cut(q, "/")
	if e == nil && parseRecord(s, name).Code == "rate_limited" {
		g.blocked = time.Now().Add(12 * time.Hour)
		if c.backoff != nil && c.backoff.SetMeta(key, strconv.FormatInt(g.blocked.Unix(), 10)) != nil {
			slog.Error("could not persist WHOIS cooldown")
		}
		return "", rateLimited
	}
	return s, e
}

func (c *Checker) registry(ctx context.Context, tld string) (string, error) {
	res := c.discovery.DoChan(tld, func() (any, error) {
		lookupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		return c.resolveRegistry(lookupCtx, tld)
	})
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case v := <-res:
		if v.Err != nil {
			return "", v.Err
		}
		return v.Val.(string), nil
	}
}

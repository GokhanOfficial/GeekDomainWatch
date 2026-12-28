package checker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/singleflight"
)

const (
	redirectorBase = "https://rdap.org/domain"
	ianaBootstrap  = "https://data.iana.org/rdap/dns.json"

	bootstrapTTL   = 24 * time.Hour
	bootstrapRetry = 5 * time.Minute

	// Shorter cooldowns are waited out, longer ones fall through to WHOIS.
	maxRDAPWait = 5 * time.Second

	maxRDAPCooldowns = 1024
)

var errBootstrap = errors.New("unusable RDAP bootstrap file")

// await joins or starts the one running call for key. The call outlives the
// caller that started it, so a cancelled check does not fail the others.
func await[T any](ctx context.Context, group *singleflight.Group, key string, timeout time.Duration, fn func(context.Context) (T, error)) (T, error) {
	res := group.DoChan(key, func() (any, error) {
		callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer cancel()
		return fn(callCtx)
	})
	var zero T
	select {
	case <-ctx.Done():
		return zero, ctx.Err()
	case v := <-res:
		if v.Err != nil {
			return zero, v.Err
		}
		return v.Val.(T), nil
	}
}

// rdapBase returns the URL prefix for looking up d and whether it belongs to
// the registry that runs d itself, so that its 404 is conclusive. An empty base
// means there is no RDAP service.
func (c *Checker) rdapBase(ctx context.Context, d string) (string, bool) {
	// A custom base replaces the public services unless both are set.
	custom := c.base != redirectorBase && c.bootstrapURL == ianaBootstrap
	_, zone, _ := strings.Cut(d, ".")
	if base := c.zones[zone]; base != "" && !custom {
		return base, true
	}
	// Separately run zones without their own RDAP must not hit the parent TLD's RDAP.
	if zoneWHOIS(d) != "" && !custom {
		return "", false
	}
	name := tld(d)
	if base := c.direct[name]; base != "" {
		return base, true
	}
	if custom {
		return c.base, false
	}
	// The parent registry does not know names in separately run zones.
	authoritative := zoneWHOIS(d) == ""
	bases := c.bootstrap(ctx)
	if base := bases[name]; base != "" {
		return base, authoritative
	}
	if base := c.extra[name]; base != "" {
		return base, authoritative
	}
	if bases == nil {
		return c.base, false
	}
	return "", authoritative
}

// bootstrap returns the registry RDAP services by TLD, or nil if the file was
// never loaded. A failed refresh keeps the last valid copy.
func (c *Checker) bootstrap(ctx context.Context) map[string]string {
	cached := func() (map[string]string, bool) {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.bases, time.Now().Before(c.basesUntil)
	}
	bases, fresh := cached()
	if fresh {
		return bases
	}
	// The space keeps this key apart from TLDs.
	loaded, e := await(ctx, &c.discovery, "rdap bootstrap", 10*time.Second, func(ctx context.Context) (map[string]string, error) {
		if bases, fresh := cached(); fresh {
			return bases, nil
		}
		next, e := c.fetchBootstrap(ctx)
		c.mu.Lock()
		defer c.mu.Unlock()
		if e != nil {
			slog.Warn("RDAP bootstrap refresh failed", "code", classify(e, "network"))
			c.basesUntil = time.Now().Add(bootstrapRetry)
			return c.bases, nil
		}
		c.bases, c.basesUntil = next, time.Now().Add(bootstrapTTL)
		return next, nil
	})
	if e != nil {
		return bases
	}
	return loaded
}

func (c *Checker) fetchBootstrap(ctx context.Context) (map[string]string, error) {
	req, e := http.NewRequestWithContext(ctx, "GET", c.bootstrapURL, nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "GeekDomainWatch/1.0")
	resp, e := c.client.Do(req)
	if e != nil {
		return nil, e
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errBootstrap
	}
	b, e := read(resp.Body, 4<<20)
	if e != nil {
		return nil, e
	}
	return parseBootstrap(b)
}

// parseBootstrap reads an RFC 9224 file. HTTPS is preferred; a few registries
// (.kg, .mg) offer plain HTTP only.
func parseBootstrap(b []byte) (map[string]string, error) {
	var file struct{ Services [][][]string }
	if e := json.Unmarshal(b, &file); e != nil {
		return nil, errBootstrap
	}
	bases := map[string]string{}
	for _, service := range file.Services {
		if len(service) < 2 {
			continue
		}
		base := ""
		for _, raw := range service[1] {
			u, e := url.Parse(raw)
			if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
				continue
			}
			if u.Scheme == "https" || u.Scheme == "http" && base == "" {
				base = strings.TrimRight(u.String(), "/") + "/domain"
			}
			if u.Scheme == "https" {
				break
			}
		}
		if base == "" {
			continue
		}
		for _, name := range service[0] {
			bases[strings.ToLower(name)] = base
		}
	}
	if len(bases) == 0 {
		return nil, errBootstrap
	}
	return bases, nil
}

// rdapGet sends a request unless its host, or one it redirects to, asked us to
// back off. A short cooldown is waited out and the request repeated once.
func (c *Checker) rdapGet(req *http.Request) (*http.Response, error) {
	client := *c.client
	follow := client.CheckRedirect
	client.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if follow != nil {
			if e := follow(r, via); e != nil {
				return e
			}
		} else if len(via) > 5 {
			return errors.New("too many redirects")
		}
		return c.rdapReady(r.Context(), r.URL.Host)
	}
	for attempt := 0; ; attempt++ {
		if e := c.rdapReady(req.Context(), req.URL.Host); e != nil {
			return nil, e
		}
		resp, e := client.Do(req)
		if e != nil || resp.StatusCode != http.StatusTooManyRequests {
			return resp, e
		}
		wait := retryAfter(resp.Header.Get("Retry-After"), time.Now())
		c.setRDAPCooldown(resp.Request.URL.Host, wait)
		if attempt > 0 || wait > maxRDAPWait {
			return resp, nil
		}
		// A drained body lets the connection be reused.
		io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		// The limited host may be a redirect target. Waiting for it inside
		// CheckRedirect would use up the client's timeout for the request.
		if e := c.rdapReady(req.Context(), resp.Request.URL.Host); e != nil {
			return nil, e
		}
	}
}

// setRDAPCooldown extends the cooldown of host, never shortens it.
func (c *Checker) setRDAPCooldown(host string, wait time.Duration) {
	host = strings.ToLower(host)
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	for h, until := range c.rdapUntil {
		if !now.Before(until) {
			delete(c.rdapUntil, h)
		}
	}
	until := now.Add(wait)
	if !until.After(c.rdapUntil[host]) {
		return
	}
	if _, known := c.rdapUntil[host]; !known {
		for h := range c.rdapUntil {
			if len(c.rdapUntil) < maxRDAPCooldowns {
				break
			}
			delete(c.rdapUntil, h)
		}
	}
	c.rdapUntil[host] = until
}

// rdapReady waits for a short cooldown of host and refuses during a long one.
func (c *Checker) rdapReady(ctx context.Context, host string) error {
	host = strings.ToLower(host)
	for {
		c.mu.Lock()
		wait := time.Until(c.rdapUntil[host])
		if wait <= 0 {
			delete(c.rdapUntil, host)
		}
		c.mu.Unlock()
		if wait <= 0 {
			return nil
		}
		if wait > maxRDAPWait {
			return pausedError{wait}
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// retryAfter reads delay seconds or an HTTP date, limited to a sane range.
func retryAfter(v string, now time.Time) time.Duration {
	const low, high = time.Second, time.Hour
	v = strings.TrimSpace(v)
	if n, e := strconv.ParseInt(v, 10, 64); e == nil && n >= 0 {
		return max(low, time.Duration(min(n, int64(high/time.Second)))*time.Second)
	}
	if t, e := http.ParseTime(v); e == nil {
		return min(high, max(low, t.Sub(now)))
	}
	return time.Minute
}

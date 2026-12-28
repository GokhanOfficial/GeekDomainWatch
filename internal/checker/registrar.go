package checker

import (
	"context"
	"regexp"
	"strings"
	"time"
)

const (
	registrarTTL   = 7 * 24 * time.Hour
	registrarRetry = 10 * time.Minute
	maxRegistrars  = 1024
)

type registrarEntry struct {
	org   string // empty after a failed lookup
	until time.Time
}

// registrarQuery holds the query prefix for registrar objects at registries
// whose domain records name the registrar only by handle.
var registrarQuery = map[string]string{
	"whois.tcinet.ru": "",
	"whois.marnet.mk": "-T registrar ",
	"whois.nic.cz":    "-T registrar ",
}

// The leading alphanumeric keeps a reply from injecting WHOIS options.
var registrarHandle = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// registrarOrg replaces a registrar handle with the organization behind it. It
// returns the handle itself whenever that is not possible.
func (c *Checker) registrarOrg(ctx context.Context, host, handle string) string {
	prefix, ok := registrarQuery[host]
	if !ok || !registrarHandle.MatchString(handle) {
		return handle
	}
	key := host + " " + strings.ToUpper(handle)
	cached := func() (string, bool) {
		c.mu.Lock()
		defer c.mu.Unlock()
		v := c.registrars[key]
		return v.org, time.Now().Before(v.until)
	}
	org, fresh := cached()
	if !fresh {
		org, _ = await(ctx, &c.discovery, key, 20*time.Second, func(ctx context.Context) (string, error) {
			if org, fresh := cached(); fresh {
				return org, nil
			}
			org, ttl := "", registrarRetry
			if s, e := c.query(ctx, host, prefix+handle); e == nil {
				f := fields(s)
				if strings.EqualFold(f["nic-hdl"], handle) || strings.EqualFold(f["registrar"], handle) {
					org = f["org"]
				}
			}
			if org != "" {
				ttl = registrarTTL
			}
			c.storeRegistrar(key, registrarEntry{org, time.Now().Add(ttl)})
			return org, nil
		})
	}
	if org == "" {
		return handle
	}
	return org
}

func (c *Checker) storeRegistrar(key string, v registrarEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.registrars) >= maxRegistrars {
		for k, old := range c.registrars {
			if !time.Now().Before(old.until) {
				delete(c.registrars, k)
			}
		}
		for k := range c.registrars {
			if len(c.registrars) < maxRegistrars {
				break
			}
			delete(c.registrars, k)
		}
	}
	c.registrars[key] = v
}

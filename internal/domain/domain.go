package domain

import (
	"errors"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

var invalid = errors.New("invalid host")

func Host(raw string) (string, error) {
	h, e := idna.Lookup.ToASCII(strings.TrimSpace(raw))
	h = strings.ToLower(strings.TrimSuffix(h, "."))
	if e != nil || len(h) > 253 || !strings.Contains(h, ".") {
		return "", invalid
	}
	if _, e := netip.ParseAddr(h); e == nil {
		return "", invalid
	}
	for _, l := range strings.Split(h, ".") {
		if len(l) == 0 || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return "", invalid
		}
		for _, r := range l {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return "", invalid
			}
		}
	}
	return h, nil
}

func ParseInput(raw string) (string, string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") && !strings.HasPrefix(raw, "//") {
		raw = "//" + raw
	}
	u, e := url.Parse(raw)
	if e != nil || strings.HasSuffix(u.Host, ":") {
		return "", "", invalid
	}
	if u.Port() != "" {
		p, _ := strconv.Atoi(u.Port())
		if p < 1 || p > 65535 {
			return "", "", invalid
		}
	}
	h, e := Host(u.Hostname())
	if e != nil {
		return "", "", e
	}
	d, e := publicsuffix.EffectiveTLDPlusOne(h)
	if e != nil {
		return "", "", invalid
	}
	suffix, icann := publicsuffix.PublicSuffix(h)
	if !icann {
		// Accept registered PSL private suffixes (e.g. eu.org, uk.com, github.io, pages.dev)
		// whose top-level label is a real ICANN TLD, while rejecting unknown/local TLDs.
		dot := strings.LastIndexByte(suffix, '.')
		if dot < 0 {
			return "", "", invalid
		}
		if _, topICANN := publicsuffix.PublicSuffix(suffix[dot+1:]); !topICANN {
			return "", "", invalid
		}
	}
	return d, h, nil
}

func Target(raw, d string) (string, error) {
	h, e := Host(raw)
	if e != nil || h != d && !strings.HasSuffix(h, "."+d) {
		return "", invalid
	}
	return h, nil
}

func Days(in []int) ([]int, error) {
	d := slices.Clone(in)
	slices.Sort(d)
	slices.Reverse(d)
	if len(d) == 0 || len(d) > 12 || d[0] > 365 || d[len(d)-1] < 1 || len(slices.Compact(d)) != len(in) {
		return nil, errors.New("invalid thresholds")
	}
	return d, nil
}

package domain

import (
	"slices"
	"strings"
	"testing"
)

func TestInputs(t *testing.T) {
	for in, want := range map[string]string{
		"https://user@Sub.Example.COM.:444/a?b#c": "sub.example.com",
		"bücher.example.com":                      "xn--bcher-kva.example.com",
		"example.com:443":                         "example.com",
	} {
		d, h, e := ParseInput(in)
		if d != "example.com" || h != want || e != nil {
			t.Fatal(in, d, h, e)
		}
	}

	// Diverse ICANN TLDs, multi-level ccTLDs, IDNs, and PSL private suffixes (eu.org, CentralNic, cloud/dev hosts).
	validCases := []struct {
		in, domain, host string
	}{
		{"sample.eu.org", "sample.eu.org", "sample.eu.org"},
		{"https://app.sample.eu.org:8443/path", "sample.eu.org", "app.sample.eu.org"},
		{"demo.uk.com", "demo.uk.com", "demo.uk.com"},
		{"www.demo.us.org.", "demo.us.org", "www.demo.us.org"},
		{"demo.github.io", "demo.github.io", "demo.github.io"},
		{"site.pages.dev", "site.pages.dev", "site.pages.dev"},
		{"app.vercel.app", "app.vercel.app", "app.vercel.app"},
		{"node.duckdns.org", "node.duckdns.org", "node.duckdns.org"},
		{"dev.is-a.dev", "dev.is-a.dev", "dev.is-a.dev"},
		{"example.com.tr", "example.com.tr", "example.com.tr"},
		{"sub.example.tr", "example.tr", "sub.example.tr"},
		{"example.co.uk", "example.co.uk", "example.co.uk"},
		{"example.org.uk", "example.org.uk", "example.org.uk"},
		{"example.ai", "example.ai", "example.ai"},
		{"example.io", "example.io", "example.io"},
		{"example.dev", "example.dev", "example.dev"},
		{"example.de", "example.de", "example.de"},
		{"example.co.jp", "example.co.jp", "example.co.jp"},
		{"example.com.br", "example.com.br", "example.com.br"},
		{"örnek.com.tr", "xn--rnek-4qa.com.tr", "xn--rnek-4qa.com.tr"},
	}
	for _, tc := range validCases {
		d, h, e := ParseInput(tc.in)
		if e != nil || d != tc.domain || h != tc.host {
			t.Fatalf("ParseInput(%q) = (%q, %q, %v), want (%q, %q, nil)", tc.in, d, h, e, tc.domain, tc.host)
		}
	}

	// Bare suffixes (both ICANN and private), unknown/local TLDs, IPs, and malformed hosts must be rejected.
	for _, s := range []string{
		"127.0.0.1", "[::1]", "localhost", "foo.local", "foo.internal",
		"com", "com.tr", "eu.org", "github.io", "pages.dev", "uk.com",
		"example.invalid", "example.zzzz", "sub.example.zzzz",
		"example..com", "-bad.example.com", "bad-.example.com",
		"example.com:99999", strings.Repeat("a", 64) + ".example.com", "foo_bar.example.com",
	} {
		if d, h, e := ParseInput(s); e == nil {
			t.Fatalf("ParseInput(%q) unexpectedly succeeded: (%q, %q)", s, d, h)
		}
	}

	for _, s := range []string{"badexample.com", "api.example.com:80", "https://api.example.com", "example.com/path"} {
		if _, e := Target(s, "example.com"); e == nil {
			t.Fatal(s)
		}
	}
	if v, e := Target("WWW.example.com.", "example.com"); e != nil || v != "www.example.com" {
		t.Fatal(v, e)
	}
	if v, e := Target("api.sample.eu.org", "sample.eu.org"); e != nil || v != "api.sample.eu.org" {
		t.Fatal(v, e)
	}
	if days, e := Days([]int{1, 365, 7}); e != nil || !slices.Equal(days, []int{365, 7, 1}) {
		t.Fatal(days, e)
	}
	for _, d := range [][]int{nil, {1, 1}, {0}, {366}, make([]int, 13)} {
		if _, e := Days(d); e == nil {
			t.Fatal(d)
		}
	}
}

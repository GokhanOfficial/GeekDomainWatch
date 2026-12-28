package checker

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRDAPBaseOrder(t *testing.T) {
	_, c, _ := newRDAPNet(t)
	c.zones = map[string]string{"uk.com": "https://zone.example/domain"}
	c.direct = map[string]string{"ch": "https://direct.example/domain"}
	c.extra = map[string]string{"io": "https://extra.example/domain", "example": "https://unused.example/domain"}
	listed := c.bootstrap(context.Background())["com"]
	for _, tc := range []struct {
		domain, base  string
		authoritative bool
	}{
		{"example.uk.com", "https://zone.example/domain", true},
		{"example.ch", "https://direct.example/domain", true},
		{"example.com", listed, true},
		{"example.example", listed, true}, // IANA wins over the built-in list
		{"example.io", "https://extra.example/domain", true},
		{"example.gb.net", "", false}, // separately run zone without RDAP skips parent TLD RDAP
		{"example.org", "", true},
	} {
		if base, authoritative := c.rdapBase(context.Background(), tc.domain); base != tc.base || authoritative != tc.authoritative {
			t.Errorf("%s: %q %v", tc.domain, base, authoritative)
		}
	}
	// The redirecting service does not know the extra registries.
	c.bases, c.bootstrapURL = nil, "http://127.0.0.1:0/"
	expireBootstrap(c)
	if base, _ := c.rdapBase(context.Background(), "example.io"); base != c.extra["io"] {
		t.Error(base)
	}
	if base, authoritative := c.rdapBase(context.Background(), "example.com"); base != c.base || authoritative {
		t.Error(base, authoritative)
	}
}

func TestBuiltInRDAPServers(t *testing.T) {
	c := New()
	for name, servers := range map[string]map[string]string{"direct": c.direct, "extra": c.extra, "zones": c.zones} {
		for key, base := range servers {
			u, e := url.Parse(base)
			if e != nil || u.Scheme != "https" || u.Host == "" || !strings.HasSuffix(u.Path, "/domain") {
				t.Errorf("%s %s: %q", name, key, base)
			}
			if name == "zones" && specialWHOIS[key] == "" {
				t.Errorf("zone %s has no WHOIS fallback", key)
			}
			if name == "extra" && c.direct[key] != "" {
				t.Errorf("%s would lose its WHOIS fallback", key)
			}
		}
	}
	for tld, want := range map[string]string{
		"bz": "https://rdap.identitydigital.services/rdap/domain", "kz": "https://rdap.nic.kz/domain",
		"co": "https://rdap.registry.co/co/domain", "xn--90a3ac": "https://rdap.rnids.rs/domain",
	} {
		if c.extra[tld] != want {
			t.Errorf("%s: %q", tld, c.extra[tld])
		}
	}
	if c.zones["co.com"] != "https://rdap.centralnic.com/co.com/domain" || c.zones["it.com"] != "https://rdap.it.com/domain" {
		t.Error(c.zones["co.com"], c.zones["it.com"])
	}
	if c.extra["ws"] != "" {
		t.Error("ws RDAP omits registrar name; WHOIS should be used")
	}
}

func TestExtraRDAPFallsBackToWHOIS(t *testing.T) {
	const good = "Registry Expiry Date: 2028-09-13T00:00:00Z\n"
	fromWHOIS := Result{Source: "whois", Expiry: day(2028, 9, 13)}
	for _, d := range []string{"example.io", "example.uk.com"} {
		n, c, _ := newRDAPNet(t)
		c.extra = map[string]string{"io": n.URL + "/registry/domain"}
		c.zones = map[string]string{"uk.com": n.URL + "/registry/domain"}
		if r := c.Domain(context.Background(), d); r != (Result{Source: "rdap", Expiry: day(2028, 9, 13)}) {
			t.Errorf("%s: %+v", d, r)
		}
		whois := errors.New("unreachable")
		c.query = func(_ context.Context, h, _ string) (string, error) {
			if h == ianaWHOIS {
				return "whois: whois.example.com", nil
			}
			return good, whois
		}
		// Asked directly, the registry's own 404 stands when WHOIS is down.
		n.registry.Store(http.NotFoundHandler().(http.HandlerFunc))
		if r := c.Domain(context.Background(), d); r != (Result{Source: "rdap", Code: "not_found"}) {
			t.Errorf("%s absent: %+v", d, r)
		}
		whois = nil
		for _, h := range []http.HandlerFunc{limited("120"), func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }} {
			clear(c.rdapUntil)
			n.registry.Store(h)
			if r := c.Domain(context.Background(), d); r != fromWHOIS {
				t.Errorf("%s: %+v", d, r)
			}
		}
		if n.fallbacks.Load() != 0 {
			t.Error("asked the redirecting service")
		}
	}
}

func TestDENICQueryCoversIDN(t *testing.T) {
	const d = "xn--mnchen-3ya.de"
	// DENIC may print the name in a charset that is not UTF-8.
	const body = "Domain: m\xfcnchen.de\nDomain-Ace: " + d + "\nStatus: connect\n"
	c, seen := stub(t, 404, "", map[string]string{"whois.iana.org": "whois: whois.denic.de", "whois.denic.de": body})
	if r := c.Domain(context.Background(), d); r != (Result{Source: SourceUnpublished}) || (*seen)[len(*seen)-1] != "whois.denic.de -T dn,ace "+d {
		t.Fatal(r, *seen)
	}
}

// Without the bare name the record is not recognized and its footer looks like
// a limit.
func TestPacingIgnoresQueryFlags(t *testing.T) {
	for host, q := range map[string]string{"whois.denic.de": "-T dn,ace example.de", "whois.jprs.jp": "example.jp/e"} {
		c := New()
		var calls atomic.Int32
		name := strings.TrimSuffix(q[strings.LastIndexByte(q, ' ')+1:], "/e")
		c.dial = replies(&calls, "Domain: "+name+"\nStatus: connect\nCreated: 2001-01-01\nrate limit exceeded\n")
		if _, e := c.lookup(context.Background(), host, q); e != nil || !c.gates[host].blocked.IsZero() {
			t.Error(q, e)
		}
	}
}

func TestMoreExpiryFormats(t *testing.T) {
	for _, tc := range []struct {
		domain, body string
		want         int64
	}{
		{"example.edu", "Domain Name: EXAMPLE.EDU\nDomain record activated:    01-Jan-2001\nDomain expires:             31-Jul-2028\n", day(2028, 7, 31)},
		{"example.bo", "Dominio: example.bo\nFecha de registro: 2004-11-19\nFecha de vencimiento: 2028-09-13\n", day(2028, 9, 13)},
		{"example.com.bd", "Domain Name: example.com.bd\nExpiry Date: 05/06/2028\n", day(2028, 6, 5)},
		{"example.im", "Domain Name: example.im\nExpiry Date: 05/06/2028 00:59:52\n", day(2028, 6, 5) + 59*60 + 52},
		{"example.ac.uk", "Domain:\n\texample.ac.uk\n\nRenewal date:\n\tWednesday 26th Jul 2028\n\nEntry updated:\n\tSunday 26th April 2026\n", day(2028, 7, 26)},
		{"example.ac.uk", "Renewal date:\r\n\tFriday 1st September 2028\r\n", day(2028, 9, 1)},
	} {
		if r := parseRecord(tc.body, tc.domain); r.Expiry != tc.want || r.Code != "" {
			t.Errorf("%s: %+v, want %d", tc.domain, r, tc.want)
		}
	}
	for _, tc := range [][2]string{
		{"example.com", "Renewal date:\n\tWednesday 26th Jul 2028\n"},
		{"example.ac.uk", "Renewal date:\n\tunknown\n"},
		{"example.bd", "Expiry Date: 31/02/2028\n"},
	} {
		if r := parseRecord(tc[1], tc[0]); r.Expiry != 0 {
			t.Errorf("%q: %+v", tc, r)
		}
	}
}

func TestSecondLevelWHOISRouting(t *testing.T) {
	for d, host := range map[string]string{"example.it.com": "whois.it.com", "example.pp.ua": "whois.pp.ua", "example.ac.uk": "whois.ja.net"} {
		c, seen := stub(t, 404, "", map[string]string{host: "Expiration Date: 13-Sep-2028 12:59:05 UTC\n"})
		if r := c.Domain(context.Background(), d); r.Source != "whois" || r.Expiry == 0 || len(*seen) != 1 {
			t.Errorf("%s: %+v %v", d, r, *seen)
		}
	}
}

func TestIDNSiblingsShareLocalRules(t *testing.T) {
	unpublished := func(registrar string) Result { return Result{Source: SourceUnpublished, Registrar: registrar} }
	for _, tc := range []struct {
		domain, body string
		want         Result
	}{
		{"example.xn--e1a4c", "Domain: example.xn--e1a4c\n\nRegistrar:\n        Name: Example EU\n", unpublished("Example EU")},
		{"example.xn--qxa6a", "Domain: example.xn--qxa6a\n\nRegistrar:\n        Name: Example EU\n", unpublished("Example EU")},
		{"example.xn--90ae", "DOMAIN NAME: example.xn--90ae\nregistration status: busy, active\n", unpublished("")},
		{"example.xn--j6w193g", "Expiry Date: 05-04-2028\n", Result{Expiry: day(2028, 4, 5)}},
		{"example.xn--4dbrk0ce", "validity: 05-06-2028\n", Result{Expiry: day(2028, 6, 5)}},
		{"example.xn--mgberp4a5d4ar", "Domain Name: example.xn--mgberp4a5d4ar\nRegistrant Name: Holder\nName Server: ns1.example.com\n", unpublished("")},
		{"example.xn--mgbaam7a8h", "Domain Name: example.xn--mgbaam7a8h\nRegistrar Name: Example AE\n", unpublished("Example AE")},
		{"example.xn--mgba3a4f16a", "domain: example.xn--mgba3a4f16a\nnserver: ns1.example.com\n", unpublished("")},
	} {
		if r := parseRecord(tc.body, tc.domain); r != tc.want {
			t.Errorf("%s: %+v", tc.domain, r)
		}
	}
	if policyTLD("example.xn--90a3ac") != "rs" || policyTLD("example.com") != "com" {
		t.Error("policyTLD")
	}
	// RDAP replies follow the same policy, discovery keeps the real TLD.
	c, _ := stub(t, 200, rdapDomain("example.xn--e1a4c", rdapRegistrar), nil)
	if r := c.Domain(context.Background(), "example.xn--e1a4c"); r != unpublished("Example Registrar") {
		t.Error(r)
	}
	c, seen := stub(t, 404, "", nil)
	c.Domain(context.Background(), "example.xn--e1a4c")
	if len(*seen) != 1 || (*seen)[0] != "whois.iana.org xn--e1a4c" {
		t.Error(*seen)
	}
}

func TestMoreWithheldRegistries(t *testing.T) {
	for _, tld := range []string{"om", "tn", "aw"} {
		d := "example." + tld
		if r := parseRecord("Domain Name: "+d+"\nRegistrar Name: Example\n", d); r != (Result{Source: SourceUnpublished, Registrar: "Example"}) {
			t.Errorf("%s: %+v", tld, r)
		}
	}
	// .qa publishes expiry in RDAP; a dateless WHOIS fallback during an RDAP
	// outage must return an error so the worker preserves the known date.
	n, c, _ := newRDAPNet(t)
	c.extra = map[string]string{"qa": n.URL + "/registry/domain"}
	n.registry.Store(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }))
	c.query = func(_ context.Context, h, _ string) (string, error) {
		if h == ianaWHOIS {
			return "whois: whois.registry.qa", nil
		}
		return "Domain Name: example.qa\nRegistrar Name: Example QA\n", nil
	}
	if r := c.Domain(context.Background(), "example.qa"); r.Source == SourceUnpublished || r.Code != "no_expiry" {
		t.Errorf("qa RDAP outage: %+v", r)
	}
	// HTML 404 pages from broken RDAP servers must not mark domains absent.
	n2, c2, _ := newRDAPNet(t)
	c2.extra = map[string]string{"ng": n2.URL + "/registry/domain"}
	n2.registry.Store(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(404)
		w.Write([]byte("<h1>404 Not Found</h1>"))
	}))
	c2.query = func(_ context.Context, h, _ string) (string, error) {
		if h == ianaWHOIS {
			return "whois: whois.nic.net.ng", nil
		}
		return "", context.DeadlineExceeded
	}
	if r := c2.Domain(context.Background(), "example.com.ng"); r.Code != "timeout" {
		t.Errorf("html 404 fallback: %+v", r)
	}
	for value, source := range map[string]string{"N/A": SourceUnpublished, "soon": ""} {
		if r := parseRecord("Domain Name: example.dz\nRegistrar: Example\nExpiry Date: "+value+"\n", "example.dz"); r.Source != source {
			t.Errorf("dz %s: %+v", value, r)
		}
	}
}

func TestLegacyTLSCertificateIsRead(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	end := time.Now().Add(time.Hour)
	leaf := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "example.com"}, DNSNames: []string{"example.com"}, NotBefore: end.Add(-2 * time.Hour), NotAfter: end}
	der, _ := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	for _, suite := range []uint16{tls.TLS_ECDHE_RSA_WITH_AES_128_CBC_SHA, tls.TLS_RSA_WITH_AES_128_CBC_SHA, tls.TLS_RSA_WITH_3DES_EDE_CBC_SHA} {
		c := New()
		c.roots = x509.NewCertPool() // legacy TLS must not weaken the verdict
		c.dial = func(context.Context, string, string) (net.Conn, error) {
			a, b := net.Pipe()
			go func() {
				defer b.Close()
				tls.Server(b, &tls.Config{
					Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
					MinVersion:   tls.VersionTLS10, MaxVersion: tls.VersionTLS10, CipherSuites: []uint16{suite},
				}).Handshake()
			}()
			return a, nil
		}
		if r := c.SSL(context.Background(), "example.com", 443); r.Code != "" || r.Expiry != end.Unix() || !r.Covers || r.Trusted {
			t.Errorf("%s: %+v", tls.CipherSuiteName(suite), r)
		}
		if r := c.SSL(context.Background(), "other.example", 443); r.Covers {
			t.Errorf("%s: %+v", tls.CipherSuiteName(suite), r)
		}
	}
}

func TestEmptyWHOISReplyIsANetworkError(t *testing.T) {
	for _, body := range []string{"", "\r\n"} {
		for _, resolve := range []error{nil, errors.New("no such host")} {
			c := New()
			c.dial = func(context.Context, string, string) (net.Conn, error) {
				return &fakeConn{peer: "192.0.2.1:43", body: body, err: io.EOF}, nil
			}
			c.resolve = func(context.Context, string) ([]netip.Addr, error) {
				return []netip.Addr{netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2")}, resolve
			}
			s, e := c.exchangeHost(context.Background(), "whois.example.com", "example.com")
			if s != "" || !errors.Is(e, io.ErrUnexpectedEOF) || classify(e, "network") != "network" {
				t.Errorf("%q: %q %v", body, s, e)
			}
		}
	}
}

func TestMissingWHOISNeedsAnIANARecord(t *testing.T) {
	c := New()
	reply := ""
	c.query = func(context.Context, string, string) (string, error) { return reply, nil }
	for _, tc := range []struct{ tld, reply string }{
		{"org", "domain: ORG\nstatus: ACTIVE\n"},
		// IANA prints the Unicode form of IDN TLDs in "domain".
		{"xn--e1a4c", "domain:       ею\ndomain-ace:   XN--E1A4C\n"},
	} {
		reply = tc.reply
		if _, e := c.registry(context.Background(), tc.tld); !errors.Is(e, errNoWHOIS) || !c.servers[tc.tld].missing {
			t.Error(tc.tld, e)
		}
	}
	for _, reply = range []string{"Service temporarily unavailable\n", "domain: OTHER\n", "% This query returned 0 objects.\n"} {
		if _, e := c.registry(context.Background(), "net"); !errors.Is(e, io.ErrUnexpectedEOF) || c.servers["net"].missing {
			t.Errorf("%q: %v", reply, e)
		}
		for _, old := range []record{{host: "whois.example.com"}, {missing: true}} {
			c.servers["com"] = old
			h, e := c.registry(context.Background(), "com")
			if left := time.Until(c.servers["com"].until); h != old.host || errors.Is(e, errNoWHOIS) != old.missing || left > registryRetry {
				t.Errorf("%q: %q %v %v", reply, h, e, left)
			}
		}
	}
}

// The worker would otherwise add a full quota pause to what is left of one.
func TestLongBlockReportsItsRemainder(t *testing.T) {
	c := New()
	c.dial = func(context.Context, string, string) (net.Conn, error) {
		a, b := net.Pipe()
		go func() { defer b.Close(); bufio.NewReader(b).ReadString('\n') }()
		t.Error("blocked host contacted")
		return a, nil
	}
	c.gates = map[string]*gate{"whois.example.com": {loaded: true, lock: make(chan struct{}, 1), blocked: time.Now().Add(3 * time.Hour)}}
	c.servers["com"] = record{host: "whois.example.com", until: time.Now().Add(time.Hour)}
	if r := c.whois(context.Background(), "example.com"); r.Code != "rate_limited" || r.RetryAfter < 10790 || r.RetryAfter > 10800 {
		t.Fatalf("%+v", r)
	}
}

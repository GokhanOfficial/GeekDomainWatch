package checker

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/ssrf"
)

func TestRDAP(t *testing.T) {
	for _, code := range []int{200, 429, 404, 500, 204} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(code)
				if code == 200 {
					fmt.Fprint(w, `{"events":[{"eventAction":"expiration","eventDate":"2028-09-13T00:00:00Z"}],"entities":[{"roles":["registrar"],"vcardArray":["vcard",[["fn",{},"text","Registrar"]]]}]}`)
				}
			}))
			defer server.Close()
			c := New()
			c.base = server.URL
			c.client = server.Client()
			iana := 0
			hops := 0
			c.query = func(ctx context.Context, h, q string) (string, error) {
				switch h {
				case "whois.iana.org":
					iana++
					return "whois: registry.example.com", nil
				case "registry.example.com":
					return "Registrar WHOIS Server: registrar.example.com", nil
				case "registrar.example.com":
					hops++
					return "Registrar: Registrar\r\nExpires on..............: 2028-Sep-13.", nil
				}
				return "", errors.New("host")
			}
			for range 2 {
				r := c.Domain(context.Background(), "example.com")
				if r.Code != "" || r.Registrar != "Registrar" || r.Expiry != time.Date(2028, 9, 13, 0, 0, 0, 0, time.UTC).Unix() {
					t.Fatal(r)
				}
				if code == 200 && (r.Source != "rdap" || iana != 0) || code != 200 && r.Source != "whois" {
					t.Fatal(r)
				}
			}
			if code != 200 && (iana != 1 || hops != 2) {
				t.Fatal(iana, hops)
			}
		})
	}
}

func TestWHOIS(t *testing.T) {
	for _, v := range []string{
		"2028.09.13", "13.09.2028", "1.6.2028 12:00:00", "13-Sep-2028",
		"2028-09-13 12:00:00 UTC", "2028-09-13T10:00:00Z", "2028-09-13",
		"20280913", "2028/09/13",
	} {
		if parseWHOIS("Registry Expiry Date: "+v).Expiry == 0 {
			t.Fatal(v)
		}
	}
	// JPRS (.jp) bracketed format & .ir hyphenated format
	if parseWHOIS("[Expires on]                    2028/09/13").Expiry == 0 {
		t.Fatal("jprs bracketed format")
	}
	if parseWHOIS("expire-date: 2028-09-13").Expiry == 0 {
		t.Fatal("expire-date format")
	}
	// A private suffix without a registry endpoint must not look like a failed WHOIS lookup.
	c := New()
	var seenHost, seenQuery string
	c.query = func(_ context.Context, h, q string) (string, error) {
		seenHost, seenQuery = h, q
		return "", errors.New("should not be queried")
	}
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("unexpected parent RDAP query")
	}))
	defer server.Close()
	c.base = server.URL
	c.client = server.Client()
	for _, lookup := range []func(context.Context, string) Result{c.Domain, c.whois} {
		res := lookup(context.Background(), "sample.eu.org")
		if seenHost != "" || res.Code != "" || res.Source != "psl" || res.Expiry != 0 {
			t.Fatalf("private suffix lookup = (%q, %q, %+v)", seenHost, seenQuery, res)
		}
	}
	c.query = func(_ context.Context, h, q string) (string, error) {
		seenHost, seenQuery = h, q
		return "Registry Expiry Date: 2028-09-13T00:00:00Z\n", nil
	}
	res := c.whois(context.Background(), "demo.uk.com")
	if seenHost != "whois.centralnic.com" || res.Code != "" || res.Expiry == 0 {
		t.Fatalf("uk.com whois = (%q, %+v)", seenHost, res)
	}
	for s, want := range map[string]string{"limit exceeded": "rate_limited", "No match for": "not_found", "unrelated": "no_expiry"} {
		if parseWHOIS(s).Code != want {
			t.Fatal(s)
		}
	}
	a, b := net.Pipe()
	defer b.Close()
	go func() { b.Read(make([]byte, 64)); fmt.Fprint(b, "partial") }()
	_, e := exchange(a, "example.com", 20*time.Millisecond)
	if classify(e, "network") != "timeout" {
		t.Fatal(e)
	}
	if classify(ssrf.ErrBlocked, "network") != "blocked" {
		t.Fatal("blocked")
	}
}

func TestTLS(t *testing.T) {
	for _, expired := range []bool{false, true} {
		key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		now := time.Now()
		end := now.Add(time.Hour)
		if expired {
			end = now.Add(-time.Hour)
		}
		leaf := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "example.com"}, DNSNames: []string{"*.example.com"}, NotBefore: now.Add(-2 * time.Hour), NotAfter: end}
		der, _ := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
		cert, _ := x509.ParseCertificate(der)
		if covers(cert, "x.y.example.com") || covers(cert, "example.com") || !covers(cert, "x.example.com") {
			t.Fatal("wildcard")
		}
		if !covers(&x509.Certificate{Subject: leaf.Subject}, "example.com") {
			t.Fatal("cn")
		}
		c := New()
		c.dial = func(ctx context.Context, n, addr string) (net.Conn, error) {
			if !strings.HasSuffix(addr, ":8443") {
				t.Error(addr)
			}
			a, b := net.Pipe()
			go func() {
				defer b.Close()
				tls.Server(b, &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}).Handshake()
			}()
			return a, nil
		}
		r := c.SSL(context.Background(), "x.example.com", 8443)
		if r.Code != "" || !r.Covers || r.Trusted || r.Expiry != end.Unix() {
			t.Fatal(r)
		}
		c.roots = x509.NewCertPool()
		c.roots.AddCert(cert)
		r = c.SSL(context.Background(), "x.example.com", 8443)
		if r.Trusted == expired {
			t.Fatal(r)
		}
		if c.SSL(context.Background(), "example.com", 65536).Code == "" {
			t.Fatal("port")
		}
	}
}

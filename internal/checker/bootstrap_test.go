package checker

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// rdapNet serves a bootstrap file at /dns.json, a stand-in for the redirecting
// public service below /fallback and a registry below /registry.
type rdapNet struct {
	*httptest.Server
	bootstrap atomic.Value // func(http.ResponseWriter)
	registry  atomic.Value // http.HandlerFunc

	files, fallbacks, lookups atomic.Int32
}

func newRDAPNet(t *testing.T) (*rdapNet, *Checker, *[]string) {
	t.Helper()
	n := &rdapNet{}
	mux := http.NewServeMux()
	mux.HandleFunc("/dns.json", func(w http.ResponseWriter, _ *http.Request) {
		n.files.Add(1)
		n.bootstrap.Load().(func(http.ResponseWriter))(w)
	})
	mux.HandleFunc("/fallback/", func(w http.ResponseWriter, _ *http.Request) {
		n.fallbacks.Add(1)
		w.WriteHeader(http.StatusNotFound)
	})
	mux.HandleFunc("/registry/domain/", func(w http.ResponseWriter, r *http.Request) {
		n.lookups.Add(1)
		n.registry.Load().(http.HandlerFunc)(w, r)
	})
	n.Server = httptest.NewServer(mux)
	t.Cleanup(n.Close)
	n.serve(`{"services":[[["COM","example"],["` + n.URL + `/registry/"]]]}`)
	n.registry.Store(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, rdapDomain(r.URL.Path[strings.LastIndexByte(r.URL.Path, '/')+1:], `,"events":[{"eventAction":"expiration","eventDate":"2028-09-13"}]`))
	}))
	c, seen := stub(t, 500, "", nil)
	c.client, c.bootstrapURL, c.base = n.Client(), n.URL+"/dns.json", n.URL+"/fallback"
	c.zones, c.extra = nil, nil // these name real servers
	return n, c, seen
}

func (n *rdapNet) serve(body string) {
	n.bootstrap.Store(func(w http.ResponseWriter) { fmt.Fprint(w, body) })
}

func expireBootstrap(c *Checker) {
	c.mu.Lock()
	c.basesUntil = time.Now().Add(-time.Second)
	c.mu.Unlock()
}

func TestParseBootstrap(t *testing.T) {
	got, e := parseBootstrap([]byte(`{"services":[
		[["COM","net"],["http://plain.example/rdap/","https://secure.example/rdap"]],
		[["kg"],["http://plain.example"]],
		[["bad"],["ftp://files.example/","https://user@login.example/","https:///x","https://query.example/?a=","::"]],
		[["short"]]
	]}`))
	want := map[string]string{
		"com": "https://secure.example/rdap/domain",
		"net": "https://secure.example/rdap/domain",
		"kg":  "http://plain.example/domain",
	}
	if e != nil || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatal(got, e)
	}
	for _, body := range []string{"", "<html>", "{}", `{"services":[]}`, `{"services":[[["com"],["ftp://files.example/"]]]}`} {
		if got, e := parseBootstrap([]byte(body)); e == nil {
			t.Errorf("%q accepted: %v", body, got)
		}
	}
}

func TestBootstrapRoutesDirectly(t *testing.T) {
	n, c, seen := newRDAPNet(t)
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if r := c.Domain(context.Background(), fmt.Sprintf("example%d.com", i)); r != (Result{Source: "rdap", Expiry: day(2028, 9, 13)}) {
				t.Error(r)
			}
		}()
	}
	wg.Wait()
	if n.files.Load() != 1 || n.lookups.Load() != 12 || n.fallbacks.Load() != 0 || len(*seen) != 0 {
		t.Fatal(n.files.Load(), n.lookups.Load(), n.fallbacks.Load(), *seen)
	}
}

func TestBootstrapUnlistedTLDGoesStraightToWHOIS(t *testing.T) {
	n, c, _ := newRDAPNet(t)
	for whois, want := range map[string]Result{
		"whois: whois.example.com": {Source: "whois", Expiry: day(2028, 9, 13)},
		"domain: ORG":              {Source: "whois", Code: "no_expiry"},
	} {
		clear(c.servers)
		c.query = func(_ context.Context, h, _ string) (string, error) {
			if h == "whois.iana.org" {
				return whois, nil
			}
			return "Expires: 2028-09-13", nil
		}
		if r := c.Domain(context.Background(), "example.org"); r != want {
			t.Errorf("%s: %+v", whois, r)
		}
	}
	if n.fallbacks.Load() != 0 || n.lookups.Load() != 0 {
		t.Fatal("contacted RDAP for an unlisted TLD")
	}
}

func TestBootstrapNotFoundIsAuthoritative(t *testing.T) {
	n, c, _ := newRDAPNet(t)
	n.registry.Store(http.NotFoundHandler().(http.HandlerFunc))
	c.query = func(context.Context, string, string) (string, error) { return "", errors.New("unreachable") }
	if r := c.Domain(context.Background(), "example.com"); r != (Result{Source: "rdap", Code: "not_found"}) {
		t.Error(r)
	}
	// The .com registry knows nothing about names in the separately run zone.
	if r := c.Domain(context.Background(), "example.uk.com"); r != (Result{Source: "whois", Code: "network"}) {
		t.Error(r)
	}
}

func TestBootstrapFailureHandling(t *testing.T) {
	n, c, _ := newRDAPNet(t)
	good := n.bootstrap.Load()
	broken := func(w http.ResponseWriter) { w.WriteHeader(http.StatusBadGateway) }
	n.bootstrap.Store(broken)
	// Never loaded: use the public service and do not hammer the file.
	for range 2 {
		c.Domain(context.Background(), "example.com")
	}
	if n.files.Load() != 1 || n.fallbacks.Load() != 2 {
		t.Fatal(n.files.Load(), n.fallbacks.Load())
	}
	n.bootstrap.Store(good)
	expireBootstrap(c)
	if r := c.Domain(context.Background(), "example.com"); r.Expiry == 0 || n.files.Load() != 2 {
		t.Fatal(r, n.files.Load())
	}
	// Loaded once: a failed refresh keeps the last valid copy.
	for i, body := range []string{"", "<html>", `{"services":[]}`} {
		if n.serve(body); i == 0 {
			n.bootstrap.Store(broken)
		}
		expireBootstrap(c)
		for range 2 {
			if r := c.Domain(context.Background(), "example.com"); r.Source != "rdap" || r.Expiry == 0 {
				t.Fatal(body, r)
			}
		}
		if n.files.Load() != int32(3+i) || n.fallbacks.Load() != 2 {
			t.Fatal(n.files.Load(), n.fallbacks.Load())
		}
	}
}

func TestCustomBaseSkipsPublicBootstrap(t *testing.T) {
	c := New()
	c.base = "http://rdap.example/domain"
	if base, authoritative := c.rdapBase(context.Background(), "com"); base != c.base || authoritative {
		t.Fatal(base, authoritative)
	}
	if base, authoritative := c.rdapBase(context.Background(), "ch"); base != c.direct["ch"] || !authoritative {
		t.Fatal(base, authoritative)
	}
}

func TestBootstrapUsesSSRFGuard(t *testing.T) {
	n, c, _ := newRDAPNet(t)
	c.client = New().client
	if r := c.Domain(context.Background(), "example.com"); r.Expiry != 0 || n.files.Load() != 0 || n.fallbacks.Load() != 0 {
		t.Fatal(r, n.files.Load(), n.fallbacks.Load())
	}
	// A bootstrap entry must not open a way into the private network either.
	c.bases = map[string]string{"com": n.URL + "/registry/domain"}
	c.basesUntil = time.Now().Add(time.Hour)
	if r, _ := c.rdap(context.Background(), "example.com"); r.Code != "blocked" || n.lookups.Load() != 0 {
		t.Fatal(r, n.lookups.Load())
	}
}

func TestRetryAfter(t *testing.T) {
	now := time.Date(2028, 9, 13, 12, 0, 0, 0, time.UTC)
	for v, want := range map[string]time.Duration{
		"":                    time.Minute,
		"soon":                time.Minute,
		"-5":                  time.Minute,
		"0":                   time.Second,
		" 30 ":                30 * time.Second,
		"999999":              time.Hour,
		"9223372036854775807": time.Hour,
		now.Add(90 * time.Second).Format(http.TimeFormat): 90 * time.Second,
		now.Add(-time.Hour).Format(http.TimeFormat):       time.Second,
		now.Add(48 * time.Hour).Format(http.TimeFormat):   time.Hour,
	} {
		if got := retryAfter(v, now); got != want {
			t.Errorf("%q: %v, want %v", v, got, want)
		}
	}
}

func limited(after string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", after)
		w.WriteHeader(http.StatusTooManyRequests)
	}
}

func TestRDAPBackoffIsPerHost(t *testing.T) {
	n, c, _ := newRDAPNet(t)
	ok := n.registry.Load()
	n.registry.Store(limited("120"))
	for _, d := range []string{"example.com", "example.example"} {
		if r, _ := c.rdap(context.Background(), d); r.Code != "rate_limited" {
			t.Fatal(r)
		}
	}
	if n.lookups.Load() != 1 {
		t.Fatal("limited host contacted again", n.lookups.Load())
	}
	other := httptest.NewServer(ok.(http.HandlerFunc))
	defer other.Close()
	c.bases["net"] = other.URL + "/domain"
	if r, _ := c.rdap(context.Background(), "example.net"); r.Expiry == 0 {
		t.Fatal("other host affected", r)
	}
	// A redirect must not lead to the limited host either.
	hop := httptest.NewServer(http.RedirectHandler(n.URL+"/registry/domain/example.org", http.StatusFound))
	defer hop.Close()
	c.bases["org"] = hop.URL
	if r, _ := c.rdap(context.Background(), "example.org"); r.Code != "rate_limited" || n.lookups.Load() != 1 {
		t.Fatal(r, n.lookups.Load())
	}
}

func TestRDAPShortBackoffRetriesOnce(t *testing.T) {
	n, c, _ := newRDAPNet(t)
	ok := n.registry.Load().(http.HandlerFunc)
	n.registry.Store(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.lookups.Load() == 1 {
			limited("1")(w, r)
			return
		}
		ok(w, r)
	}))
	if r, _ := c.rdap(context.Background(), "example.com"); r.Expiry == 0 || n.lookups.Load() != 2 {
		t.Fatal(r, n.lookups.Load())
	}
	n.lookups.Store(0)
	n.registry.Store(limited("4"))
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if r, _ := c.rdap(ctx, "example.com"); r.Code != "timeout" || n.lookups.Load() != 1 || time.Since(start) > 2*time.Second {
		t.Fatal(r, n.lookups.Load(), time.Since(start))
	}
}

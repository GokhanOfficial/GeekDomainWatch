package checker

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFootersAreNotLimits(t *testing.T) {
	const footer = "% Exceeding query rate leads to a block: query rate limit, too many requests, try again later\n# rate limit exceeded\n"
	for _, tc := range []struct{ body, code string }{
		{"No match for \"EXAMPLE.COM\".\nNOTICE: a query rate limit applies.\n", "not_found"},
		{"No match for example.com\n" + footer, "not_found"},
		{"% No match for example.com\n" + footer, "not_found"},
		{"% nothing found\n" + footer, "not_found"},
		{"Domain: example.com\nStatus: reserved\n" + footer, "no_expiry"},
		{"The query rate of this service is monitored.\n", "no_expiry"},
		{"Query rate exceeded\n", "rate_limited"},
		{"You are exceeding query rate\n", "rate_limited"},
		{"% Query rate limit exceeded\n", "rate_limited"},
		{"WHOIS LIMIT EXCEEDED\n% names not found are not logged\n", "rate_limited"},
	} {
		if r := parseRecord(tc.body, "example.com"); r.Code != tc.code {
			t.Errorf("%q: %+v, want %s", tc.body, r, tc.code)
		}
	}
}

func TestAnswersWithPolicyTextDoNotBlockTheHost(t *testing.T) {
	const notice = "remarks: query rate limit applies, too many requests are refused\n"
	for _, tc := range []struct {
		host, q, body string
		limited       bool
	}{
		{"whois.iana.org", "com", "domain: COM\nwhois: whois.example.com\n" + notice, false},
		{"whois.iana.org", "com", "refer: whois.example.com\n" + notice, false},
		{"whois.example.com", "EXAMPLE-RU", "nic-hdl: EXAMPLE-RU\norg: Example Registrar\n" + notice, false},
		{"whois.example.com", "-T registrar REG-EXAMPLE", "registrar: REG-EXAMPLE\norg: Example Registrar\n" + notice, false},
		{"whois.iana.org", "com", "Too many requests\n", true},
	} {
		c := New()
		var calls atomic.Int32
		c.dial = replies(&calls, tc.body)
		_, e := c.lookup(context.Background(), tc.host, tc.q)
		if errors.Is(e, rateLimited) != tc.limited || c.gates[tc.host].blocked.IsZero() == tc.limited {
			t.Errorf("%s %q: %v %v", tc.host, tc.body, e, c.gates[tc.host].blocked)
		}
	}
}

func TestLongIntervalNoticeIsNotWaitedOut(t *testing.T) {
	c := NewWithBackoff(noStore{t})
	var calls atomic.Int32
	c.dial = replies(&calls, "please maintain at least 90-second interval\n")
	start := time.Now()
	for range 2 {
		_, e := c.lookup(context.Background(), "whois.example.com", "example.com")
		if n := retrySeconds(e); !errors.Is(e, rateLimited) || n < 80 || n > 91 {
			t.Fatal(e, n)
		}
	}
	if calls.Load() != 1 || time.Since(start) > time.Second {
		t.Fatal(calls.Load(), time.Since(start))
	}
}

func TestResultCarriesRetryAfter(t *testing.T) {
	n, c, _ := newRDAPNet(t)
	n.registry.Store(limited("120"))
	// The first reply carries the header, the second is refused locally.
	for range 2 {
		if r, _ := c.rdap(context.Background(), "example.com"); r.Code != "rate_limited" || r.RetryAfter < 115 || r.RetryAfter > 121 {
			t.Fatalf("%+v", r)
		}
	}
	// RDAP comes back long before the WHOIS quota does.
	c.query = func(_ context.Context, h, _ string) (string, error) {
		if h == "whois.iana.org" {
			return "whois: whois.example.com", nil
		}
		return "", rateLimited
	}
	if r := c.Domain(context.Background(), "example.com"); r.Code != "rate_limited" || r.RetryAfter < 110 || r.RetryAfter > 121 {
		t.Fatalf("%+v", r)
	}
	// Without a hint from RDAP the WHOIS quota decides.
	n.registry.Store(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }))
	clear(c.rdapUntil)
	if r := c.Domain(context.Background(), "example.com"); r.Code != "rate_limited" || r.RetryAfter != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestRegistryCacheSurvivesFailures(t *testing.T) {
	c := New()
	reply, failure, calls := "domain: ORG\n", error(nil), 0
	c.query = func(ctx context.Context, _, _ string) (string, error) {
		calls++
		// Several TLDs queue for this one server, so waiting must fit in.
		if end, ok := ctx.Deadline(); !ok || time.Until(end) < 30*time.Second {
			t.Error("discovery deadline too short", time.Until(end))
		}
		return reply, failure
	}
	for range 2 {
		if _, e := c.registry(context.Background(), "org"); !errors.Is(e, errNoWHOIS) {
			t.Fatal(e)
		}
	}
	if calls != 1 {
		t.Fatal("missing service not cached", calls)
	}
	stale := func(host string) { c.servers["com"] = record{host: host, until: time.Now().Add(-time.Second)} }
	for _, broken := range []struct {
		body string
		err  error
	}{{"", errors.New("unreachable")}, {"", rateLimited}, {"", nil}} {
		reply, failure, calls = broken.body, broken.err, 0
		stale("whois.example.com")
		for range 2 {
			if h, e := c.registry(context.Background(), "com"); h != "whois.example.com" || e != nil {
				t.Fatal(h, e)
			}
		}
		if left := time.Until(c.servers["com"].until); calls != 1 || left > 6*time.Minute || left < 4*time.Minute {
			t.Fatal(calls, left)
		}
		// Without an older copy the failure is reported and not cached.
		if _, e := c.registry(context.Background(), "net"); e == nil || errors.Is(e, errNoWHOIS) {
			t.Fatal(e)
		}
		if _, ok := c.servers["net"]; ok {
			t.Fatal("failure cached")
		}
	}
	reply, failure = "whois: new.example.com\n", nil
	stale("whois.example.com")
	if h, e := c.registry(context.Background(), "com"); h != "new.example.com" || e != nil {
		t.Fatal(h, e)
	}
}

func TestRDAPCooldownsAreNormalizedAndBounded(t *testing.T) {
	c := New()
	c.setRDAPCooldown("RDAP.example.com", time.Minute)
	if e := c.rdapReady(context.Background(), "rdap.EXAMPLE.com"); !errors.Is(e, rateLimited) || retrySeconds(e) < 58 {
		t.Fatal(e)
	}
	c.rdapUntil["gone.example.com"] = time.Now().Add(-time.Second)
	c.setRDAPCooldown("rdap.example.com", time.Second) // never shortens
	if _, ok := c.rdapUntil["gone.example.com"]; ok || time.Until(c.rdapUntil["rdap.example.com"]) < 50*time.Second {
		t.Fatal(c.rdapUntil)
	}
	for i := range maxRDAPCooldowns + 20 {
		c.setRDAPCooldown(fmt.Sprintf("h%d.example.com", i), time.Minute)
	}
	if len(c.rdapUntil) > maxRDAPCooldowns {
		t.Fatal(len(c.rdapUntil))
	}
}

// The pause must not be spent inside the redirect, where it counts against the
// client's own timeout.
func TestRDAPRedirectedBackoffKeepsRequestBudget(t *testing.T) {
	n, c, _ := newRDAPNet(t)
	ok := n.registry.Load().(http.HandlerFunc)
	n.registry.Store(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.lookups.Load() == 1 {
			limited("1")(w, r)
			return
		}
		time.Sleep(400 * time.Millisecond)
		ok(w, r)
	}))
	hop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, n.URL+"/registry"+r.URL.Path, http.StatusFound)
	}))
	defer hop.Close()
	c.rdapBase(context.Background(), "com")
	c.bases["org"] = hop.URL + "/domain"
	client := *c.client
	client.Timeout = 1200 * time.Millisecond
	c.client = &client
	if r, _ := c.rdap(context.Background(), "example.org"); r.Code != "" || r.Expiry == 0 {
		t.Fatalf("%+v", r)
	}
}

func TestTWDateWithZoneOnly(t *testing.T) {
	r := parseRecord("Domain Name: example.tw\n   Record expires on 2028-09-13 (UTC+8)\n", "example.tw")
	if want := time.Date(2028, 9, 12, 16, 0, 0, 0, time.UTC).Unix(); r.Expiry != want || r.Code != "" {
		t.Fatalf("%+v, want %d", r, want)
	}
}

func TestUnavailableIsActive(t *testing.T) {
	for s, want := range map[string]bool{
		"UNAVAILABLE": false, "Not Available": false, "ok": false,
		"available": true, "Unavailable, reserved": true,
	} {
		if inactive(s) != want {
			t.Errorf("%q: %v", s, !want)
		}
	}
}

// A slow registry must not make discovery of the others fail.
func TestDiscoveryQueueIsPatient(t *testing.T) {
	c := New()
	c.dial = func(context.Context, string, string) (net.Conn, error) {
		a, b := net.Pipe()
		go func() {
			defer b.Close()
			q, _ := bufio.NewReader(b).ReadString('\n')
			fmt.Fprintf(b, "whois: whois.%s.example.com\n", strings.TrimSpace(q))
		}()
		return a, nil
	}
	errs := make(chan error, 3)
	for _, tld := range []string{"aa", "bb", "cc"} {
		go func() { _, e := c.registry(context.Background(), tld); errs <- e }()
	}
	for range 3 {
		if e := <-errs; e != nil {
			t.Error(e)
		}
	}
}

// Closing the connection is how a deadline ends an exchange; the caller must
// still learn that it was a timeout.
func TestDeadlineDuringExchangeIsATimeout(t *testing.T) {
	c := New()
	c.dial = func(context.Context, string, string) (net.Conn, error) {
		a, b := net.Pipe()
		go bufio.NewReader(b).ReadString('\n') // never answers
		return a, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, e := c.exchangeHost(ctx, "whois.example.com", "example.com"); classify(e, "network") != "timeout" {
		t.Fatal(e)
	}
}

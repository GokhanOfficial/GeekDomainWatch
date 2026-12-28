package checker

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRegistrarHandles(t *testing.T) {
	for _, tc := range []struct{ host, domain, record, query, object, want string }{
		{"whois.tcinet.ru", "example.ru", "domain:        EXAMPLE.RU\norg:           \nregistrar:     EXAMPLE-RU\npaid-till:     2028-09-13T00:00:00Z\n", "EXAMPLE-RU", "% TCI Whois Service.\n\nnic-hdl:       EXAMPLE-RU\norg:           Example Registrar RU\nwww:           https://registrar.example\n", "Example Registrar RU"},
		{"whois.marnet.mk", "example.mk", "domain:       example.mk\nregistrar:    EXAMPLE-REG\nexpire:       13.09.2028\n\ncontact:      EX-1\norg:          Holder\n", "-T registrar EXAMPLE-REG", "registrar:    EXAMPLE-REG\norg:          Example Registrar MK\n", "Example Registrar MK"},
		{"whois.nic.cz", "example.cz", "domain:       example.cz\nregistrar:    REG-EXAMPLE\nexpire:       13.09.2028\n", "-T registrar REG-EXAMPLE", "registrar:    REG-EXAMPLE\norg:          Example Registrar, s.r.o.\n", "Example Registrar, s.r.o."},
		{"whois.tcinet.ru", "example.ru", "registrar:     EXAMPLE-RU\npaid-till:     2028-09-13T00:00:00Z\n", "EXAMPLE-RU", "No entries found\n", "EXAMPLE-RU"},
		{"whois.tcinet.ru", "example.ru", "registrar:     EXAMPLE-RU\npaid-till:     2028-09-13T00:00:00Z\n", "EXAMPLE-RU", "nic-hdl: OTHER-RU\norg: Other\n", "EXAMPLE-RU"},
		{"whois.tcinet.ru", "example.ru", "registrar:     EXAMPLE-RU\npaid-till:     2028-09-13T00:00:00Z\n", "EXAMPLE-RU", "", "EXAMPLE-RU"},
		// Names and anything that could be read as WHOIS options stay as they are.
		{"whois.nic.cz", "example.cz", "registrar:    Example Registrar\nexpire: 13.09.2028\n", "", "", "Example Registrar"},
		{"whois.nic.cz", "example.cz", "registrar:    -T\nexpire: 13.09.2028\n", "", "", "-T"},
		{"whois.example.com", "example.com", "registrar:    REG-EXAMPLE\nexpire: 13.09.2028\n", "", "", "REG-EXAMPLE"},
	} {
		c := New()
		c.servers[tld(tc.domain)] = record{host: tc.host, until: time.Now().Add(time.Hour)}
		objects := 0
		c.query = func(_ context.Context, h, q string) (string, error) {
			switch {
			case h != tc.host:
				t.Errorf("host %s", h)
			case q == tc.domain:
				return tc.record, nil
			case q != tc.query:
				t.Errorf("query %q", q)
			}
			objects++
			if tc.object == "" {
				return "", errors.New("unreachable")
			}
			return tc.object, nil
		}
		for range 2 {
			if r := c.whois(context.Background(), tc.domain); r != (Result{Expiry: day(2028, 9, 13), Registrar: tc.want}) {
				t.Errorf("%s: %+v, want %q", tc.domain, r, tc.want)
			}
		}
		// Failures are remembered as well, so they cost one query, not one per domain.
		if want := min(1, len(tc.query)); objects != want {
			t.Errorf("%s %q: %d object queries, want %d", tc.domain, tc.want, objects, want)
		}
	}
}

func TestRegistrarHandleSingleflightAndCancellation(t *testing.T) {
	c := New()
	var calls atomic.Int32
	release := make(chan struct{})
	c.query = func(context.Context, string, string) (string, error) {
		calls.Add(1)
		<-release
		return "nic-hdl: EXAMPLE-RU\norg: Example Registrar\n", nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if got := c.registrarOrg(ctx, "whois.tcinet.ru", "EXAMPLE-RU"); got != "EXAMPLE-RU" {
		t.Fatal(got)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got := c.registrarOrg(context.Background(), "whois.tcinet.ru", "EXAMPLE-RU"); got != "Example Registrar" {
				t.Error(got)
			}
		}()
	}
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
}

func TestRegistrarCacheIsBounded(t *testing.T) {
	c := New()
	c.query = func(_ context.Context, _, q string) (string, error) {
		return "nic-hdl: " + q + "\norg: Org " + q + "\n", nil
	}
	for i := range maxRegistrars + 50 {
		if h := fmt.Sprintf("EX%d-RU", i); c.registrarOrg(context.Background(), "whois.tcinet.ru", h) != "Org "+h {
			t.Fatal(h)
		}
	}
	if len(c.registrars) > maxRegistrars {
		t.Fatal(len(c.registrars))
	}
}

const zaFooter = "\n>>> Last update of WHOIS database: 2028-01-01T00:00:00Z <<<\n\n# --\n\n# For more information on Whois status codes, please visit https://status.example/epp\n# The use of this Whois facility is subject to terms and conditions.\n"

func TestZASecondLevelFormats(t *testing.T) {
	for _, d := range []string{"example.org.za", "example.net.za", "example.web.za"} {
		for body, want := range map[string]Result{
			"Domain Name: " + d + "\nRegistry Domain ID: ex_DOMAIN\nRegistrar WHOIS Server: \nRegistrar URL: \nUpdated Date: 2025-01-31T12:24:55Z\nCreation Date: 2010-01-01T07:30:00Z\nRegistry Expiry Date: 2028-09-13T00:00:00Z\nRegistrar Registration Expiration Date: 2030-01-01T00:00:00Z\nRegistrar: Example ZA\nReseller: \nDomain Status: ok https://status.example/epp#ok\nName Server: ns1.example.com\n": {Expiry: day(2028, 9, 13), Registrar: "Example ZA"},
			"Available\nDomain: " + d + "\n\nNo information was found matching that query.\n":                      {Code: "not_found"},
			"Available\nDomain: " + d + "\nPremium domain name\n\nNo information was found matching that query.\n": {Code: "not_found"},
			// Reserved by the registry: neither registered nor free to register.
			"Reserved:    Registry\nDomain Name: " + d + "\n": {Code: "no_expiry"},
		} {
			if r := parseRecord(body+zaFooter, d); r != want {
				t.Errorf("%s: %+v, want %+v\n%s", d, r, want, body)
			}
		}
	}
}

func TestIRWithoutDate(t *testing.T) {
	unpublished := Result{Source: SourceUnpublished}
	for body, want := range map[string]Result{
		"domain:\t\texample.ir\nremarks:\tThe information about this domain is confidential\n":                       unpublished,
		"domain:\t\texample.ir\nremarks:\t(Domain Holder) Example\nremarks:\tConfidential\n":                         unpublished,
		"domain:\t\texample.ir\nremarks:\t(Domain Holder) Example\nnserver:\tns1.example.com\n":                      unpublished,
		"domain:\t\texample.ir\nremarks:\t(Domain Holder) Example\n":                                                 {Code: "no_expiry"},
		"domain:\t\texample.ir\nremarks:\tThis domain is only available for registration under certain conditions\n": {Code: "no_expiry"},
		"domain:\t\tother.ir\nnserver:\tns1.example.com\n":                                                           {Code: "no_expiry"},
		"domain:\t\texample.ir\nremarks:\tconfidential\nexpire-date:\t2028-09-13\nnserver:\tns1.example.com\n":       {Expiry: day(2028, 9, 13)},
		"domain:\t\texample.ir\nexpire-date:\tsoon\nnserver:\tns1.example.com\n":                                     {Code: "no_expiry"},
		"%ERROR:101: no entries found\n":                                                                             {Code: "not_found"},
	} {
		if r := parseRecord(body, "example.ir"); r != want {
			t.Errorf("%q: %+v, want %+v", body, r, want)
		}
	}
}

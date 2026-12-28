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
	"testing"
	"time"
)

// All fixtures are synthetic; only the layouts follow the real registries.

func day(y, m, d int) int64 { return time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC).Unix() }

func TestRegistryExpiryFormats(t *testing.T) {
	want := day(2028, 9, 13)
	for _, tc := range []struct {
		name, domain, body, registrar string
		expiry                        int64
	}{
		{"za", "example.co.za", "Domain Name: example.co.za\nRegistry Expiry Date: 2028-09-13T00:00:00Z\nRegistrar: Example Registrar\n", "Example Registrar", want},
		{"jp general", "example.jp", "[Domain Name]    EXAMPLE.JP\n[Expires on]     2028/09/13\n[Status]     Active\n", "", want},
		{"jp connected", "example.co.jp", "a. [Domain Name]    EXAMPLE.CO.JP\n[State]      Connected (2028/09/13)\n[Connected Date]   2001/03/22\n", "", want},
		{"jp registered", "example.or.jp", "[State]      Registered (2028/09/13)\r\n[Registered Date]   2001/03/22\r\n", "", want},
		{"kr", "example.co.kr", "Domain Name                 : example.co.kr\nRegistered Date             : 1999. 07. 28.\nExpiration Date             : 2028. 09. 13.\nAuthorized Agency           : Example Corp.(http://registrar.example)\n", "Example Corp.", want},
		{"it", "example.it", "Domain:             example.it\nStatus:             ok\nExpire Date:        2028-09-13\n\nRegistrant\n  Organization:     Example Holder\n\nAdmin Contact\n  Name:             Example Admin\n\nRegistrar\n  Organization:     Example Registrar SpA\n  Name:             EXAMPLE-REG\n\nNameservers\n  ns1.example.com\n", "Example Registrar SpA", want},
		{"it without registrar", "example.it", "Expire Date: 2028-09-13\n\nRegistrant\n  Organization:     Example Holder\n\nRegistrar\nNameservers\n  Organization: Wrong\n", "", want},
		{"hk", "example.com.hk", "Domain Name:  EXAMPLE.COM.HK \nDomain Name Commencement Date: 14-07-2001\nExpiry Date: 05-04-2028 \nRegistrar Name: Example HK Limited\n", "Example HK Limited", day(2028, 4, 5)},
		{"cn", "example.cn", "Domain Name: example.cn\nRegistrant: Example Holder\nSponsoring Registrar: Example CN\nExpiration Time: 2028-09-13 00:00:00\n", "Example CN", want},
		{"uk", "example.co.uk", "    Domain name:\n        example.co.uk\n\n    Registrar:\n        Example Ltd [Tag = EXAMPLE]\n        URL: https://registrar.example\n\n    Relevant dates:\n        Expiry date:  13-Sep-2028\n", "Example Ltd", want},
		{"fr", "example.fr", "domain:                        example.fr\nregistrar:                     Example FR\nExpiry Date:                   2028-09-13T00:00:00Z\n", "Example FR", want},
		{"br", "example.com.br", "domain:      example.com.br\nexpires:     20280913\n", "", want},
		{"pl", "example.pl", "DOMAIN NAME:   example.pl\nrenewal date:                   2028.09.13 00:00:00\noption expiration date:         2029.04.16 20:05:10\n\nREGISTRAR:\nExample PL\nExample Street\n", "Example PL", want},
		{"cz", "example.cz", "domain:       example.cz\nregistrar:    REG-EXAMPLE\nexpire:       13.09.2028\n", "REG-EXAMPLE", want},
		{"fi", "example.fi", "domain.............: example.fi\nexpires............: 13.9.2028 00:00:00\navailable..........: 13.10.2028 00:00:00\n\nHolder\n\nname...............: Holder\n\nRegistrar\n\nregistrar..........: Example FI\n", "Example FI", want},
		{"tw", "example.com.tw", "Domain Name: example.com.tw\n   Record expires on 2028-09-13 08:00:00 (UTC+8)\n   Record created on 2000-08-29 10:22:50 (UTC+8)\nRegistration Service Provider: Example TW\n", "Example TW", want},
		{"tw date only", "example.tw", "Record expires on 2028-09-13 (YYYY-MM-DD)\n", "", want},
		{"se", "example.se", "domain:   example.se\nexpires:   2028-09-13\nregistrar:   Example SE\n", "Example SE", want},
		{"ru", "example.ru", "domain:  EXAMPLE.RU\nregistrar: EXAMPLE-RU\npaid-till:     2028-09-13T00:00:00Z\nfree-date:     2028-10-14\n", "EXAMPLE-RU", want},
		{"dk", "example.dk", "Domain:   example.dk\nRegistered:   1999-01-10\nExpires:              2028-09-13\nRegistrar:  Example DK\n", "Example DK", want},
		{"mx", "example.com.mx", "Domain Name:       example.com.mx\nExpiration Date:   2028-09-13\nRegistrar:         Example MX\n", "Example MX", want},
		{"centralnic fraction", "example.co", "Registry Expiry Date: 2028-09-13T00:00:00.0Z\nRegistrar: Example CO\n", "Example CO", want},
		{"is", "example.is", "domain:       example.is\nexpires:      September 13 2028\n", "", want},
		{"is padded", "example.is", "expires:      May  3 2028\n", "", day(2028, 5, 3)},
		{"il", "example.co.il", "domain:       example.co.il\nvalidity:     05-06-2028\nregistrar name: Example IL\n", "Example IL", day(2028, 6, 5)},
		{"pt", "example.pt", "Domain: example.pt\nExpiration Date: 05/06/2028 00:00:00\n", "", day(2028, 6, 5)},
		{"th", "example.co.th", "Registrar:   THNIC\nExp date:                   13 Sep 2028\n", "THNIC", want},
		{"cl", "example.cl", "Registrar name: Example CL\nExpiration date: 2028-09-12 21:00:00 CLST\n", "Example CL", want},
		{"kz", "example.kz", "Expiration date........: 2028-09-13 00:00:00 (GMT+0:00)\nCurrent Registrar......: Example KZ\n", "Example KZ", want},
		{"ua", "example.com.ua", "expires:          2028-09-13 02:00:00+02\n", "", want},
		{"ee", "example.ee", "Domain:\nname:       example.ee\nexpire:     2028-09-13\n\nRegistrant:\nname:       Holder\n\nRegistrar:\nname:       Example EE\nurl:        http://registrar.example\n", "Example EE", want},
		{"sk", "example.sk", "Domain:   example.sk\nValid Until:   2028-09-13\n\nDomain registrant:   h-1\nName:   Holder\n\nAuthorised Registrar:  EX-1\n\nRegistrar:   EX-1\nName:    Example SK\n", "Example SK", want},
		{"md", "example.md", "Domain  name:   example.md\nExpires  on:     2028-09-13\n", "", want},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := parseRecord(tc.body, tc.domain)
			if r.Code != "" || r.Source != "" || r.Expiry != tc.expiry || r.Registrar != tc.registrar {
				t.Fatalf("got %+v, want %d %q", r, tc.expiry, tc.registrar)
			}
		})
	}
}

func TestExpiryFormatsStayScoped(t *testing.T) {
	for _, tc := range [][2]string{
		{"example.com", "Expiry Date: 05-04-2028\n"}, // day/month order unknown
		{"example.com", "Expiry Date: 05/04/2028\n"},
		{"example.com", "[State] Connected (2028/09/13)\n"},
		{"example.co.jp", "[State] To be suspended (2028/09/13)\n"},
		{"example.co.jp", "[State] Reserved\n"},
		{"example.co.jp", "[State] Connected (2028/99/13)\n"},
		{"example.com.hk", "Expiry Date: null\n"},
		{"example.com.hk", "Expiry Date: 31-02-2028\n"},
		{"example.gg", "Relevant dates:\n     Registry fee due on 30th April each year\n"},
	} {
		if r := parseRecord(tc[1], tc[0]); r.Expiry != 0 || r.Code != "no_expiry" || r.Source != "" {
			t.Errorf("%q: %+v", tc, r)
		}
	}
}

var withheldRecords = []struct{ domain, body, registrar string }{
	{"example.com.au", "Domain Name: example.com.au\nRegistrar WHOIS Server: whois.example.com\nLast Modified: 2026-08-15T21:50:56Z\nRegistrar Name: Example AU\nStatus: serverRenewProhibited https://status.example/#serverRenewProhibited\n", "Example AU"},
	{"example.nl", "Domain name: example.nl\nStatus:      active\n\nReseller:\n   Example Reseller\n\nRegistrar:\n   Example NL\n   Example Street\n\nCreation Date: 1999-05-27\n", "Example NL"},
	{"example.no", "NORID Handle...............: EXA1D-NORID\nDomain Name................: example.no\nRegistrar Handle...........: REG1-NORID\n\nCreated:         2001-02-26\n", ""},
	{"example.de", "Domain: example.de\nStatus: connect\n", ""},
	{"example.eu", "Domain: example.eu\nScript: LATIN\n\nRegistrant:\n        NOT DISCLOSED!\n\nTechnical:\n        Organisation: Example Tech\n\nRegistrar:\n        Name: Example EU\n        Website: https://registrar.example\n\nName servers:\n        ns1.example.com\n", "Example EU"},
	{"example.be", "Domain:\texample.be\nStatus:\tNOT AVAILABLE\nRegistered:\tTue Dec 12 2000\n\nRegistrar Technical Contacts:\n\tOrganisation:\tWrong\n\nRegistrar:\n\tName:\tExample BE\n\nFlags:\n", "Example BE"},
	{"example.at", "domain:            example.at\nregistrar:         Example AT ( https://nic.example/registrar/1 )\nregistered:        20001204 00:00:00\n", "Example AT"},
	{"example.hu", "domain:         example.hu\nrecord created: 2000-03-03\n", ""},
	{"example.lu", "domainname:     example.lu\ndomaintype:     ACTIVE\nregistrar-name:         Example LU\n", "Example LU"},
	{"example.lv", "[Domain]\nDomain: example.lv\nStatus: active\n\n[Holder]\nName: Holder\n\n[Registrar]\nType: Legal person\nName: Example LV\n\n[Nservers]\n", "Example LV"},
	{"example.lv", "[Domain]\nDomain: example.lv\nStatus: active\n\n[Holder]\nName: Holder\n", ""},
	{"example.bg", "DOMAIN NAME: example.bg (example.bg)\nregistration status: busy, active\n", ""},
	{"example.co.nz", "Domain Name: example.co.nz\nCreation Date: 1999-02-16T11:00:00Z\nRegistrar: Example NZ\nDomain Status: ok https://status.example/#ok\n", "Example NZ"},
	{"example.ro", "  Domain Name: example.ro\n  Registered On: Before 2001\n  Registrar: Example RO\n  Domain Status: OK\n", "Example RO"},
	{"example.ae", "Domain Name:                     example.ae\nRegistrar ID:                    ex\nRegistrar Name:                  Example AE\n", "Example AE"},
	{"example.com.sa", "Domain Name: EXAMPLE.COM.SA\n\nRegistrant Name: Holder\nName Server: NS1.EXAMPLE.COM\n", ""},
	{"example.pe", "Domain Name: example.pe\nSponsoring Registrar: Example PE\nDomain Status: ok\n", "Example PE"},
	{"example.ir", "domain:\t\texample.ir\nremarks:\tThe information about this domain is hidden by the domain holder\nnserver:\tns1.example.com\n", ""},
	{"example.gg", "Domain:\n     example.gg\n\nDomain Status:\n     Active\n\nRegistrar:\n     Example GG (http://registrar.example)\n\nRelevant dates:\n     Registry fee due on 30th April each year\n\nRegistration status:\n     Registered until cancelled\n", "Example GG"},
}

func TestUnpublishedExpiryNeedsConfirmedRegistration(t *testing.T) {
	for _, tc := range withheldRecords {
		// Policy footers must neither look like a limit nor like an absent domain.
		for _, body := range []string{tc.body, strings.ReplaceAll(tc.body, "\n", "\r\n"), tc.body + "\n% Subject to a rate limit; names not found are not logged.\n"} {
			if r := parseRecord(body, tc.domain); r != (Result{Source: SourceUnpublished, Registrar: tc.registrar}) {
				t.Errorf("%s: %+v", tc.domain, r)
			}
			// A record for some other name confirms nothing.
			if r := parseRecord(body, "other"+tc.domain); r.Source != "" || r.Code == "" {
				t.Errorf("other%s: %+v", tc.domain, r)
			}
		}
		// A date is always preferred when a registry does publish one.
		if r := parseRecord(tc.body+"Registry Expiry Date: 2028-09-13\n", tc.domain); r.Source != "" || r.Expiry != day(2028, 9, 13) {
			t.Errorf("%s with date: %+v", tc.domain, r)
		}
	}
	for _, tc := range []struct{ domain, body, code string }{
		{"example.com", "Domain Name: example.com\nRegistrar: Example\n", "no_expiry"},
		{"example.ir", "domain: example.ir\n", "no_expiry"},
		{"example.de", "Domain: example.de\nStatus: invalid\n", "no_expiry"},
		{"example.de", "Domain: example.de\n", "no_expiry"},
		{"example.nl", "Domain name: example.nl\nStatus: in quarantine\nRegistrar:\n   Example NL\n", "no_expiry"},
		{"example.com.au", "Domain Name: example.com.au\nRegistrar Name: Example AU\nStatus: serverHold https://status.example/#serverHold\nStatus: pendingDelete https://status.example/#pendingDelete\n", "no_expiry"},
		{"example.eu", "Domain: example.eu\nStatus: RESERVED\n", "no_expiry"},
		{"example.org.za", "Reserved:    Registry\nDomain Name: example.org.za\n", "no_expiry"},
		{"example.nl", "", "no_expiry"},
		{"example.nl", "garbage", "no_expiry"},
		{"example.ch", "Requests of this client are not permitted. Please use https://nic.example/whois/ for queries.\n", "other"},
		{"example.es", "The IP address used to perform the query is not authorised or has exceeded the established limit for queries.\n", "other"},
		{"example.es", "", "no_expiry"},
		{"example.at", "% Query rate limit exceeded\n", "rate_limited"},
	} {
		if r := parseRecord(tc.body, tc.domain); r.Source != "" || r.Expiry != 0 || r.Code != tc.code {
			t.Errorf("%q %q: %+v", tc.domain, tc.body, r)
		}
	}
}

func TestRegistryNotFoundFormats(t *testing.T) {
	for d, body := range map[string]string{
		"example.co.za":  "Available\nDomain: example.co.za\n\nNo information was found matching that query.\n",
		"example.jp":     "No match!!\n",
		"example.kr":     "The requested domain was not found in the Registry or Registrar's WHOIS Server.\n",
		"example.it":     "Domain:             example.it\nStatus:             AVAILABLE\n",
		"example.hk":     "The domain has not been registered.\n",
		"example.cn":     "No matching record.\n",
		"example.com.au": "Domain not found.\n",
		"example.nl":     "example.nl is free\n",
		"example.no":     "% No match\n",
		"example.de":     "Domain: example.de\nStatus: free\n",
		"example.eu":     "Domain: example.eu\nScript: LATIN\n\nStatus: AVAILABLE\n",
		"example.be":     "Domain:\texample.be\nStatus:\tAVAILABLE\n",
		"example.at":     "% nothing found\n",
		"example.pl":     "No information available about domain name example.pl in the Registry NASK database.\n",
		"example.co.il":  "% No data was found to match the request criteria.\n",
		"example.mx":     "No_Se_Encontro_El_Objeto/Object_Not_Found\n",
		"example.my":     ">>> Domain example.my is available for registration\n",
		"example.rs":     "%ERROR:103: Domain is not registered\n",
		"example.lu":     "% No such domain\n",
		"example.lt":     "Domain:\t\texample.lt\nStatus:\t\tavailable\n",
		"example.bg":     "DOMAIN NAME: example.bg (example.bg)\nregistration status: available\n",
		"example.hu":     "Nincs talalat / No match\n",
		"example.co":     "The queried object does not exist: DOMAIN NOT FOUND\n",
		"example.tr":     "No match found for example.tr\n",
	} {
		if r := parseRecord(body, d); r != (Result{Code: "not_found"}) {
			t.Errorf("%s: %+v", d, r)
		}
	}
}

// stub returns a checker whose RDAP endpoint always serves one reply and whose
// WHOIS network is the given map of host to body. Unknown hosts fail.
func stub(t *testing.T, status int, rdap string, whois map[string]string) (*Checker, *[]string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		fmt.Fprint(w, rdap)
	}))
	t.Cleanup(server.Close)
	c := New()
	c.base, c.client = server.URL, server.Client()
	for tld := range c.direct {
		c.direct[tld] = server.URL
	}
	var seen []string
	c.query = func(_ context.Context, h, q string) (string, error) {
		seen = append(seen, h+" "+q)
		if body, ok := whois[h]; ok {
			return body, nil
		}
		return "", errors.New("unreachable")
	}
	return c, &seen
}

func rdapDomain(name, extra string) string {
	return `{"objectClassName":"domain","ldhName":"` + name + `"` + extra + `}`
}

const rdapRegistrar = `,"entities":[{"roles":["registrar"],"handle":"1","vcardArray":["vcard",[["version",{},"text","4.0"],["fn",{},"text","Example Registrar"]]]}]`

func TestRDAPRegistrarFormats(t *testing.T) {
	for want, entity := range map[string]string{
		"Card Corp":    `{"roles":["registrar"],"jscontact_card":{"@type":"Card","name":{"full":"Card Corp"},"organizations":{"org":{"name":"Other"}}}}`,
		"Org Corp":     `{"roles":["registrar"],"jscontact_card":{"@type":"Card","organizations":{"org":{"name":"Org Corp"}}}}`,
		"Vcard Org":    `{"roles":["registrar"],"vcardArray":["vcard",[["version",{},"text","4.0"],["org",{},"text","Vcard Org"]]]}`,
		"Vcard Name":   `{"roles":["sponsor","registrar"],"handle":"7","vcardArray":["vcard",[["org",{},"text","Org"],["fn",{},"text","Vcard Name"]]]}`,
		"HANDLE-1":     `{"roles":["registrar"],"handle":"HANDLE-1","vcardArray":["vcard",[["fn",{},"text",""]]]}`,
		"After Holder": `{"roles":["registrant"],"jscontact_card":{"name":{"full":"Holder"}}},{"roles":["registrar"],"jscontact_card":{"name":{"full":"After Holder"}}}`,
	} {
		c, seen := stub(t, 200, rdapDomain("example.co.kr", `,"events":[{"eventAction":"expiration","eventDate":"2028-09-13T00:00:00Z"}],"entities":[`+entity+`]`), nil)
		if r := c.Domain(context.Background(), "example.co.kr"); r != (Result{Expiry: day(2028, 9, 13), Source: "rdap", Registrar: want}) || len(*seen) != 0 {
			t.Errorf("%s: %+v %v", want, r, *seen)
		}
	}
}

func TestRDAPExpiryEvents(t *testing.T) {
	const registry, other = `{"eventAction":"expiration","eventDate":"2028-09-13"}`, `{"eventAction":"registrar expiration","eventDate":"2030-01-01"}`
	for _, tc := range []struct {
		events string
		want   int64
	}{
		{registry + "," + other, day(2028, 9, 13)},
		{other + "," + registry, day(2028, 9, 13)},
		{other, day(2030, 1, 1)},
		{`{"eventAction":"soft expiration","eventDate":"2028-09-13T00:00:00+00:00"}`, day(2028, 9, 13)},
	} {
		c, _ := stub(t, 200, rdapDomain("example.is", `,"events":[`+tc.events+`]`), nil)
		if r := c.Domain(context.Background(), "example.is"); r.Expiry != tc.want || r.Code != "" {
			t.Errorf("%s: %+v", tc.events, r)
		}
	}
}

func TestRDAPUnpublished(t *testing.T) {
	want := Result{Source: SourceUnpublished, Registrar: "Example Registrar"}
	for _, d := range []string{"example.com.au", "example.nl", "example.no", "example.ch", "example.li"} {
		c, seen := stub(t, 200, rdapDomain(strings.ToUpper(d), `,"status":["active"]`+rdapRegistrar), nil)
		if r := c.Domain(context.Background(), d); r != want || len(*seen) != 0 {
			t.Errorf("%s: %+v %v", d, r, *seen)
		}
	}
	// RFC 9537: the registry itself declares the date as withheld.
	for _, name := range []string{`{"type":"Registry Domain Expiration Date"}`, `{"description":"Registry Expiry Date"}`} {
		c, _ := stub(t, 200, rdapDomain("example.com", rdapRegistrar+`,"redacted":[{"name":`+name+`}]`), nil)
		if r := c.Domain(context.Background(), "example.com"); r != want {
			t.Errorf("%s: %+v", name, r)
		}
	}
	for name, body := range map[string]string{
		"no identity": `{"entities":[]}`,
		"other name":  rdapDomain("other.nl", rdapRegistrar),
		"redemption":  rdapDomain("example.nl", `,"status":["redemption period"]`+rdapRegistrar),
		"deleting":    rdapDomain("example.nl", `,"status":["active","pending delete"]`+rdapRegistrar),
		"error body":  `{"errorCode":404}`,
		"malformed":   `<html>`,
		"bad date":    rdapDomain("example.nl", `,"events":[{"eventAction":"expiration","eventDate":"soon"}]`),
	} {
		c, _ := stub(t, 200, body, map[string]string{"whois.iana.org": "whois: whois.example.com"})
		if r := c.Domain(context.Background(), "example.nl"); r.Source == SourceUnpublished || r.Code == "" {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

// .ch and .li refuse port 43, so their own RDAP answer is final.
func TestDirectRDAPIsConclusive(t *testing.T) {
	for status, code := range map[int]string{404: "not_found", 429: "rate_limited", 500: "other"} {
		c, seen := stub(t, status, "", nil)
		if r := c.Domain(context.Background(), "example.ch"); r.Source != "rdap" || r.Code != code || (r.RetryAfter == 60) != (status == 429) || len(*seen) != 0 {
			t.Errorf("%d: %+v %v", status, r, *seen)
		}
	}
}

func TestFallbackKeepsRDAPKnowledge(t *testing.T) {
	const iana, host = "whois.iana.org", "whois.example.com"
	noExpiry := rdapDomain("example.com", rdapRegistrar)
	for _, tc := range []struct {
		name   string
		status int
		rdap   string
		whois  map[string]string
		want   Result
	}{
		{"registrar kept", 200, noExpiry, map[string]string{iana: "whois: " + host, host: "Expires: 2028-09-13"}, Result{Expiry: day(2028, 9, 13), Source: "whois", Registrar: "Example Registrar"}},
		{"no whois service", 200, noExpiry, map[string]string{iana: "domain: COM"}, Result{Source: "rdap", Code: "no_expiry", Registrar: "Example Registrar"}},
		{"whois contradicts", 200, noExpiry, map[string]string{iana: "whois: " + host, host: "No match"}, Result{Source: "rdap", Code: "no_expiry", Registrar: "Example Registrar"}},
		{"whois down", 200, noExpiry, map[string]string{iana: "whois: " + host}, Result{Source: "whois", Code: "network", Registrar: "Example Registrar"}},
		{"rdap error without whois", 500, "", map[string]string{iana: "domain: COM"}, Result{Source: "rdap", Code: "other"}},
		{"unsupported rdap without whois", 404, "", map[string]string{iana: "domain: COM"}, Result{Source: "whois", Code: "no_expiry"}},
		{"unsupported rdap with whois down", 404, "", map[string]string{iana: "whois: " + host}, Result{Source: "whois", Code: "network"}},
		{"unsupported rdap", 404, "", map[string]string{iana: "whois: " + host, host: "Expires: 2028-09-13"}, Result{Expiry: day(2028, 9, 13), Source: "whois"}},
	} {
		c, _ := stub(t, tc.status, tc.rdap, tc.whois)
		if r := c.Domain(context.Background(), "example.com"); r != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, r, tc.want)
		}
	}
}

// A 404 from the bootstrap service means "unknown TLD"; after a redirect it is
// the registry speaking, unless the name lives in a separately run zone.
func TestAuthoritativeRDAPNotFound(t *testing.T) {
	registry := httptest.NewServer(http.NotFoundHandler())
	defer registry.Close()
	for d, want := range map[string]Result{
		"example.uk":     {Source: "rdap", Code: "not_found"},
		"example.uk.com": {Source: "whois", Code: "network"},
	} {
		c, _ := stub(t, 200, "", map[string]string{"whois.iana.org": "domain: UK"})
		bootstrap := httptest.NewServer(http.RedirectHandler(registry.URL, http.StatusFound))
		c.base = bootstrap.URL
		if r := c.Domain(context.Background(), d); r != want {
			t.Errorf("%s: %+v", d, r)
		}
		bootstrap.Close()
	}
}

func TestRegistryRouting(t *testing.T) {
	const body = "Registry Expiry Date: 2028-09-13T00:00:00Z\n"
	for d, want := range map[string]string{
		"example.co.za":  "coza-whois.registry.net.za example.co.za",
		"example.org.za": "org-whois.registry.net.za example.org.za",
		"example.net.za": "net-whois.registry.net.za example.net.za",
		"example.web.za": "web-whois.registry.net.za example.web.za",
		"example.ae.org": "whois.centralnic.com example.ae.org",
		"example.com.de": "whois.centralnic.com example.com.de",
		"example.com.se": "whois.centralnic.com example.com.se",
		"example.co.jp":  "whois.jprs.jp example.co.jp/e",
	} {
		c, seen := stub(t, 404, "", map[string]string{"whois.iana.org": "whois: whois.jprs.jp", strings.Fields(want)[0]: body})
		if r := c.Domain(context.Background(), d); r != (Result{Source: "whois", Expiry: day(2028, 9, 13)}) || (*seen)[len(*seen)-1] != want {
			t.Errorf("%s: %+v %v", d, r, *seen)
		}
	}
}

func TestUnpublishedWHOISSkipsReferral(t *testing.T) {
	c, seen := stub(t, 404, "", map[string]string{
		"whois.iana.org":    "whois: whois.example.com",
		"whois.example.com": "Domain Name: example.com.au\nRegistrar WHOIS Server: registrar.example.com\nRegistrar Name: Example AU\n",
	})
	if r := c.Domain(context.Background(), "example.com.au"); r != (Result{Source: SourceUnpublished, Registrar: "Example AU"}) || len(*seen) != 2 {
		t.Fatal(r, *seen)
	}
}

func TestDatelessRecordFooterDoesNotTriggerCooldown(t *testing.T) {
	c := New()
	c.dial = func(context.Context, string, string) (net.Conn, error) {
		a, b := net.Pipe()
		go func() {
			defer b.Close()
			bufio.NewReader(b).ReadString('\n')
			fmt.Fprint(b, "Domain: example.at\nregistrar: Example AT\n% Queries are subject to a rate limit\n")
		}()
		return a, nil
	}
	if _, e := c.lookup(context.Background(), "whois.example.com", "example.at"); e != nil || !c.gates["whois.example.com"].blocked.IsZero() {
		t.Fatal(e, c.gates["whois.example.com"].blocked)
	}
}

func TestFailedReferralKeepsRegistrar(t *testing.T) {
	c, _ := stub(t, 404, "", map[string]string{
		"whois.iana.org":    "whois: whois.example.com",
		"whois.example.com": "Domain Name: example.com\nRegistrar WHOIS Server: registrar.example.com\nRegistrar: Example Registrar\n",
	})
	if r := c.Domain(context.Background(), "example.com"); r != (Result{Source: "whois", Code: "network", Registrar: "Example Registrar"}) {
		t.Fatal(r)
	}
}

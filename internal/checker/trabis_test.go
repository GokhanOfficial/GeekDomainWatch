package checker

import (
	"strings"
	"testing"
	"time"
)

func TestParseWHOISTrabisRegistrar(t *testing.T) {
	const registrant = "** Domain Name: example.com.tr\n\n** Registrant:\n   Example Registrant\n   Organization Name\t: Registrant Organization\n\n"
	const footer = "** Domain Servers:\nns1.example.com\nns2.example.com\n\n** Additional Info:\nCreated on..............: 2020-Sep-14.\nExpires on..............: 2028-Sep-13.\n"
	const section = "** Registrar:\nNIC Handle\t\t: exr1-metu\nOrganization Name\t: Example Registrar\nAddress\t\t\t: Example Street\nPhone\t\t\t: + 90-000-0000000-\n\n"

	for _, tc := range []struct{ name, body, want string }{
		{"section", registrant + section + footer, "Example Registrar"},
		{"crlf", strings.ReplaceAll(registrant+section+footer, "\n", "\r\n"), "Example Registrar"},
		{"value containing colon", registrant + strings.Replace(section, "Example Registrar", "Example: Registrar", 1) + footer, "Example: Registrar"},
		{"no organization in section", registrant + "** Registrar:\nNIC Handle : exr1-metu\n\n** Administrative Contact:\nOrganization Name : Other Organization\n\n" + footer, ""},
		{"no registrar section", registrant + footer, ""},
		{"inline", "Registrar: Inline Registrar\nOrganization Name: Other Organization\n" + footer, "Inline Registrar"},
		{"inline section header", registrant + "** Registrar: Inline Registrar\nOrganization Name: Other Organization\n" + footer, "Inline Registrar"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := parseWHOIS(tc.body)
			if r.Registrar != tc.want {
				t.Errorf("Registrar = %q, want %q", r.Registrar, tc.want)
			}
			if want := time.Date(2028, 9, 13, 0, 0, 0, 0, time.UTC).Unix(); r.Code != "" || r.Expiry != want {
				t.Errorf("Code = %q, Expiry = %d, want empty code and %d", r.Code, r.Expiry, want)
			}
		})
	}
}

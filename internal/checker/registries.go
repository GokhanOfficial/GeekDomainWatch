package checker

import (
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/domain"
)

// SourceUnpublished marks a confirmed registration whose registry withholds
// the expiry date by policy.
const SourceUnpublished = "unpublished"

// directRDAP lists registries that run RDAP without being in the IANA
// bootstrap file, which would otherwise mean they have none. They also refuse
// port 43, so their RDAP answer is final.
func directRDAP() map[string]string {
	return map[string]string{
		"ch": "https://rdap.nic.ch/domain",
		"li": "https://rdap.nic.li/domain",
	}
}

// extraRDAP lists official services that are missing from the IANA bootstrap
// file. Unlike those in directRDAP, they are backed by WHOIS on failure.
func extraRDAP() map[string]string {
	servers := map[string]string{
		"co":         "https://rdap.registry.co/co/domain",
		"de":         "https://rdap.denic.de/domain",
		"dm":         "https://rdap.dmdomains.dm/rdap/domain",
		"my":         "https://rdap.mynic.my/rdap/domain",
		"qa":         "https://rdap.registry.qa/domain",
		"rs":         "https://rdap.rnids.rs/domain",
		"sk":         "https://rdap.sk-nic.sk/sk/domain",
		"vu":         "https://rdap.dnrs.vu/domain",
		"xn--90a3ac": "https://rdap.rnids.rs/domain",
	}
	for _, tld := range strings.Fields("ac ag bz gi io lc me mn sh vc") {
		servers[tld] = "https://rdap.identitydigital.services/rdap/domain"
	}
	for _, tld := range strings.Fields("af ci ga ki kn kz sb so td us") {
		servers[tld] = "https://rdap.nic." + tld + "/domain"
	}
	return servers
}

// zoneRDAP lists the services of second-level zones that are run apart from
// their TLD, whose own registry answers 404 for every name in them.
func zoneRDAP() map[string]string {
	servers := map[string]string{
		"it.com": "https://rdap.it.com/domain",
	}
	for _, zone := range strings.Fields("ae.org br.com cn.com co.com com.de com.se de.com eu.com gb.net gr.com hu.net jp.net jpn.com mex.com ru.com sa.com se.net uk.com uk.net us.com us.org za.com") {
		servers[zone] = "https://rdap.centralnic.com/" + zone + "/domain"
	}
	return servers
}

type record43 struct {
	body      string
	fields    map[string]string
	registrar string
}

func dated(r record43) bool {
	for _, k := range []string{"created", "creation date", "registered", "registered on", "record created"} {
		if r.fields[k] != "" {
			return true
		}
	}
	return false
}

func sponsored(r record43) bool { return r.registrar != "" || dated(r) }

func equals(key, value string) func(record43) bool {
	return func(r record43) bool { return strings.EqualFold(r.fields[key], value) }
}

// withheld lists the registries that do not publish expiry dates, each with
// the evidence that proves a WHOIS reply describes a live registration. Never
// add a registry only because a parser failed to find its date.
//
// .es is absent on purpose: port 43 is open to approved addresses only, so a
// refused or empty reply says nothing about the domain.
var withheld = map[string]func(record43) bool{
	"ae": sponsored, // record without any dates
	"at": sponsored, // shows only the registration and change dates
	"au": sponsored, // policy: only the last modification is public, also in RDAP
	"aw": sponsored, // record without an expiry date
	"be": sponsored, // shows only the registration date
	// Only the registration status is public.
	"bg": func(r record43) bool {
		return strings.HasPrefix(strings.ToLower(r.fields["registration status"]), "busy")
	},
	"ch": sponsored,                    // RDAP only, without an expiry event
	"de": equals("status", "connect"),  // DENIC shows nothing but the status
	"dz": equals("expiry date", "n/a"), // date shown for some names only
	"eu": sponsored,                    // EURid shows no dates on port 43
	"gg": untilCancelled,               // no term: annual fee until cancelled
	"hu": dated,                        // expiry is published on the registry website only, not on port 43
	"ir": undatedIR,                    // date shown for some names only; holders can hide it
	"je": untilCancelled,               // run together with .gg
	"li": sponsored,                    // run together with .ch
	"lu": sponsored,                    // record without an expiry date
	"lv": equals("status", "active"),   // shows only the status and last update
	"nl": sponsored,                    // SIDN shows only creation and update dates
	"no": sponsored,                    // Norid shows only creation and update dates
	"nz": sponsored,                    // shows only creation and update dates
	"om": sponsored,                    // record without an expiry date
	"pe": sponsored,                    // record without any dates
	"ro": sponsored,                    // shows only the registration date
	"tn": sponsored,                    // shows only the registration date
	// Record without an expiry date or registrar.
	"sa": func(r record43) bool { return r.fields["registrant name"] != "" && r.fields["name server"] != "" },
}

// undatedIR accepts an explicit privacy remark or a delegation. Names that are
// merely restricted get a record too, but without name servers. A date that is
// present but unreadable is a parsing gap, not a withheld one.
func undatedIR(r record43) bool {
	if r.fields["expire-date"] != "" {
		return false
	}
	for _, line := range strings.Split(r.body, "\n") {
		k, v, _ := strings.Cut(line, ":")
		v = strings.ToLower(v)
		if label(k) == "remarks" && (strings.Contains(v, "hidden by the domain holder") || strings.Contains(v, "confidential")) {
			return true
		}
	}
	return r.fields["nserver"] != ""
}

func untilCancelled(r record43) bool {
	return strings.Contains(strings.ToLower(r.body), "registered until cancelled")
}

func tld(d string) string { return d[strings.LastIndexByte(d, '.')+1:] }

// idnSibling names the TLD whose registry also runs an IDN TLD under the same
// policy and with the same WHOIS format.
var idnSibling = map[string]string{
	"xn--4dbrk0ce":      "il",
	"xn--90a3ac":        "rs",
	"xn--90ae":          "bg",
	"xn--e1a4c":         "eu",
	"xn--j6w193g":       "hk",
	"xn--mgba3a4f16a":   "ir",
	"xn--mgbaam7a8h":    "ae",
	"xn--mgberp4a5d4ar": "sa",
	"xn--qxa6a":         "eu",
}

// policyTLD returns the TLD whose local parsing rules apply to d. Servers are
// always looked up by tld instead.
func policyTLD(d string) string {
	name := tld(d)
	if sibling := idnSibling[name]; sibling != "" {
		return sibling
	}
	return name
}

func sameName(raw, d string) bool {
	h, e := domain.Host(raw)
	return e == nil && h == d
}

// describes reports whether a reply is a record of d itself and does not mark
// it as available, reserved or on its way out.
func (r record43) describes(d string) bool {
	named := false
	for _, k := range []string{"domain", "domain name", "domainname", "domain-ace"} {
		for _, v := range strings.Fields(r.fields[k]) {
			named = named || sameName(v, d)
		}
	}
	if !named && !sameName(section(r.body, "domain", ""), d) {
		return false
	}
	for _, line := range strings.Split(r.body, "\n") {
		k, v, _ := strings.Cut(line, ":")
		switch label(k) {
		case "status", "domain status", "registration status", "domain state", "domaintype", "state":
			if inactive(v) {
				return false
			}
		case "reserved", "available":
			return false
		}
	}
	return true
}

func inactive(status string) bool {
	s := strings.ToLower(strings.Join(strings.Fields(status), ""))
	if strings.HasPrefix(s, "notavailable") {
		return false
	}
	s = strings.ReplaceAll(s, "unavailable", "")
	for _, v := range []string{"available", "free", "reserved", "blocked", "quarantine", "withdrawn", "redemption", "pendingdelete", "invalid", "notregistered"} {
		if strings.Contains(s, v) {
			return true
		}
	}
	return false
}

func label(k string) string {
	return strings.Join(strings.Fields(strings.Trim(strings.ToLower(k), " .\t\r*")), " ")
}

// section reads a value from the block below a header such as "Registrar:" or
// "[Registrar]". An empty key selects the first line of the block. The block
// ends at a blank line or at the next header, so contacts never leak into it.
func section(s, header, key string) string {
	inside := false
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		k, v, colon := strings.Cut(trimmed, ":")
		if !inside {
			inside = label(strings.Trim(k, "[]")) == header && (key != "" || strings.TrimSpace(v) == "")
			continue
		}
		if trimmed == "" || trimmed[0] == '[' || strings.HasSuffix(trimmed, ":") {
			inside = false
			continue
		}
		if key == "" {
			return trimmed
		}
		if !colon && line[0] != ' ' && line[0] != '\t' {
			inside = false
			continue
		}
		if v = strings.TrimSpace(v); label(k) == key && v != "" {
			return v
		}
	}
	return ""
}

// registrarKey names the field that holds the registrar inside its section.
var registrarKey = map[string]string{
	"be": "name", "ee": "name", "eu": "name", "lv": "name", "sk": "name",
	"it": "organization",
	"gg": "", "je": "", "nl": "", "pl": "", "uk": "",
}

var registrarSuffix = regexp.MustCompile(`(?i)\s*(\(\s*https?://[^)]*\)|\[Tag = [^\]]*\])$`)

func registrarName(s, d string, f map[string]string) string {
	name := ""
	if key, ok := registrarKey[policyTLD(d)]; ok {
		name = section(s, "registrar", key)
	}
	for _, k := range []string{"registrar", "registrar name", "sponsoring registrar", "registrar-name", "current registrar", "registration service provider", "authorized agency"} {
		if name == "" {
			name = f[k]
		}
	}
	if name == "" {
		name = trabisRegistrar(s)
	}
	return registrarSuffix.ReplaceAllString(name, "")
}

var (
	// Month names are cut to three letters, both forms occur.
	ordinalDate = regexp.MustCompile(`^(?:[A-Za-z]+,?\s+)?(\d{1,2})(?:st|nd|rd|th)?\s+([A-Za-z]{3})[a-z]*\s+(\d{4})$`)
	jprsState   = regexp.MustCompile(`^(?:Connected|Registered) \((\d{4}/\d{2}/\d{2})\)$`)
	twExpiry    = regexp.MustCompile(`(?mi)^\s*Record expires on (\d{4}-\d{2}-\d{2}(?: \d{2}:\d{2}:\d{2})?)\s*(\(UTC\+8\))?`)
)

// registryDate covers dates that are only unambiguous for a known registry.
func registryDate(s, d string, f map[string]string) (time.Time, bool) {
	parse := func(layout, v string) (time.Time, bool) {
		dt, e := time.Parse(layout, strings.TrimSpace(v))
		return dt, e == nil
	}
	switch policyTLD(d) {
	case "jp":
		// Organizational names carry their expiry in the state.
		if m := jprsState.FindStringSubmatch(f["state"]); m != nil {
			return parse("2006/01/02", m[1])
		}
	case "hk":
		return parse("02-01-2006", f["expiry date"])
	case "il":
		return parse("02-01-2006", f["validity"])
	case "pt":
		return parse("02/01/2006 15:04:05", f["expiration date"])
	case "im":
		return parse("02/01/2006 15:04:05", f["expiry date"])
	case "bd":
		return parse("02/01/2006", f["expiry date"])
	case "uk":
		// JANET (.ac.uk): "Wednesday 26th Jul 2028" below the header.
		if m := ordinalDate.FindStringSubmatch(section(s, "renewal date", "")); m != nil {
			return parse("2 Jan 2006", m[1]+" "+m[2]+" "+m[3])
		}
	case "cl":
		v := f["expiration date"]
		for zone, offset := range map[string]string{" CLST": " -0300", " CLT": " -0400"} {
			if t, ok := strings.CutSuffix(v, zone); ok {
				return parse("2006-01-02 15:04:05 -0700", t+offset)
			}
		}
	case "tw":
		if m := twExpiry.FindStringSubmatch(s); m != nil {
			if m[2] != "" && len(m[1]) == len(time.DateOnly) {
				return parse("2006-01-02 -0700", m[1]+" +0800")
			}
			if m[2] != "" {
				return parse("2006-01-02 15:04:05 -0700", m[1]+" +0800")
			}
			return date(m[1])
		}
	}
	return time.Time{}, false
}

var expiryKeys = []string{"registry expiry date", "registrar registration expiration date", "expiration date", "expiry date", "expires on", "paid-till", "expires", "expiration time", "expire date", "expire-date", "domain expiration date", "expiry", "expiration", "valid until", "renewal date", "free-date", "expire", "exp date", "domain expires", "fecha de vencimiento"}

// parseRecord interprets a WHOIS reply to a query for d. Registry specific
// formats and policies apply only to names below that registry.
func parseRecord(s, d string) Result {
	f := fields(s)
	r := Result{Registrar: registrarName(s, d, f), Code: "no_expiry"}
	dt, ok := registryDate(s, d, f)
	for _, k := range expiryKeys {
		if ok {
			break
		}
		dt, ok = date(f[k])
	}
	if ok {
		r.Expiry = dt.Unix()
		r.Code = ""
		return r
	}
	// A policy footer mentioning rate limits or missing names does not
	// invalidate a complete record.
	rec := record43{s, f, r.Registrar}
	if rec.describes(d) {
		if confirm := withheld[policyTLD(d)]; confirm != nil && confirm(rec) {
			return Result{Source: SourceUnpublished, Registrar: r.Registrar}
		}
		if sponsored(rec) {
			return r
		}
	}
	switch {
	case has(flatten(s), "requests of this client are not permitted", "ip address used to perform the query is not authorised", "ip address used to perform the query is not authorized", "access denied"):
		return Result{Code: "other"}
	case absent(s, d):
		r.Code = "not_found"
	case limitNotice(s):
		return Result{Code: "rate_limited"}
	}
	return r
}

func flatten(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }

func has(text string, phrases ...string) bool {
	return slices.ContainsFunc(phrases, func(v string) bool { return strings.Contains(text, v) })
}

// payload drops the "%" and "#" comment lines in which registries print their
// policy. Some send their whole answer as comments; that is kept as it is.
func payload(s string) string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if v := strings.TrimSpace(line); v != "" && v[0] != '%' && v[0] != '#' {
			out = append(out, line)
		}
	}
	if len(out) == 0 {
		return s
	}
	return strings.Join(out, "\n")
}

func limitNotice(s string) bool {
	text := flatten(payload(s))
	return has(text, "limit exceeded", "query rate exceeded", "query rate limit", "exceeding query rate", "too many requests", "try again later", "rate limit") || intervalNotice(text) > 0
}

func missingPhrase(text, d string) bool {
	return has(text, "no match", "not found", "no entries found", "no data found", "no object found", "domain available", "status: free",
		"status: available", "nothing found", "no data was found", "no such domain", "object_not_found", "has not been registered",
		"domain is not registered", "is available for registration", "no information was found matching", "no information available about domain name") ||
		d != "" && strings.Contains(text, d+" is free")
}

// absent reports an answer that d is not registered. Registries append their
// limits to such answers too, so it is asked before limitNotice; only a phrase
// in a comment gives way to a limit stated in the reply proper.
func absent(s, d string) bool {
	if missingPhrase(flatten(payload(s)), d) {
		return true
	}
	if !missingPhrase(flatten(s), d) {
		return false
	}
	for _, line := range strings.Split(strings.ToLower(s), "\n") {
		if d != "" && strings.Contains(line, d) && missingPhrase(line, d) {
			return true
		}
	}
	return !limitNotice(s)
}

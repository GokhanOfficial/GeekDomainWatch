package checker

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/ssrf"
	"golang.org/x/sync/singleflight"
)

// SourcePSL indicates a private suffix with no supported expiry lookup.
const SourcePSL = "psl"

type Result struct {
	Expiry    int64  `json:"expires_at"`
	Source    string `json:"source"`
	Registrar string `json:"registrar,omitempty"`
	Code      string `json:"error,omitempty"`
	Issuer    string `json:"issuer,omitempty"`
	Covers    bool   `json:"cert_covers_host"`
	Trusted   bool   `json:"chain_trusted"`
	// RetryAfter is the seconds until a rate limited check may be repeated, or
	// zero if only a long standing quota explains the refusal.
	RetryAfter int64 `json:"-"`
}

type record struct {
	host    string
	missing bool // the TLD has no WHOIS service
	until   time.Time
}

type Checker struct {
	backoff   BackoffStore
	gates     map[string]*gate
	clean     time.Time
	discovery singleflight.Group
	base      string
	direct    map[string]string // final RDAP services by TLD, without a WHOIS fallback
	extra     map[string]string // further RDAP services by TLD
	zones     map[string]string // RDAP services by second-level zone
	client    *http.Client
	dial      ssrf.DialFunc
	roots     *x509.CertPool
	mu        sync.Mutex
	servers   map[string]record
	query     func(context.Context, string, string) (string, error)
	resolve   func(context.Context, string) ([]netip.Addr, error)

	bootstrapURL string
	bases        map[string]string // RDAP services by TLD, replaced as a whole
	basesUntil   time.Time
	rdapUntil    map[string]time.Time // RDAP cooldowns by host
	registrars   map[string]registrarEntry
}

func New() *Checker {
	c := &Checker{
		base: redirectorBase, bootstrapURL: ianaBootstrap, direct: directRDAP(), extra: extraRDAP(), zones: zoneRDAP(),
		client: ssrf.Client(), dial: ssrf.DialContext, resolve: ssrf.Resolve,
		servers: map[string]record{}, rdapUntil: map[string]time.Time{}, registrars: map[string]registrarEntry{},
	}
	c.query = c.lookup
	return c
}

func classify(e error, def string) string {
	var n net.Error
	switch {
	case errors.Is(e, rateLimited):
		return "rate_limited"
	case errors.Is(e, ssrf.ErrBlocked):
		return "blocked"
	case errors.As(e, &n) && n.Timeout():
		return "timeout"
	case errors.Is(e, errLimit):
		return "parse"
	case errors.Is(e, errNoWHOIS):
		// Nobody publishes a date for this TLD, so retrying soon is no use.
		return "no_expiry"
	}
	return def
}

func failed(e error) Result {
	return Result{Code: classify(e, "network"), RetryAfter: retrySeconds(e)}
}

var (
	errLimit   = errors.New("response too large")
	errNoWHOIS = errors.New("registry has no WHOIS service")
)

// read returns the bytes received so far along with a connection error.
func read(r io.Reader, limit int64) ([]byte, error) {
	b, e := io.ReadAll(io.LimitReader(r, limit+1))
	if e != nil {
		return b, e
	}
	if int64(len(b)) > limit {
		return nil, errLimit
	}
	return b, nil
}

func (c *Checker) Domain(ctx context.Context, d string) Result {
	if isNoExpiryPrivateZone(d) {
		return Result{Source: SourcePSL}
	}
	r, answer := c.rdap(ctx, d)
	if r.Code == "" || c.direct[tld(d)] != "" {
		return r
	}
	w, served := c.registryWHOIS(ctx, d)
	if w.Source == "" {
		w.Source = "whois"
	}
	if w.Registrar == "" && w.Code != "not_found" {
		w.Registrar = r.Registrar
	}
	// RDAP usually recovers long before an exhausted WHOIS quota does.
	if w.Code == "rate_limited" && r.Code == "rate_limited" && (w.RetryAfter == 0 || r.RetryAfter < w.RetryAfter) {
		w.RetryAfter = r.RetryAfter
	}
	unreachable := !served || w.Code == "network" || w.Code == "timeout"
	switch {
	case answer == rdapRegistered && (!served || w.Code == "not_found"):
		return r
	case answer == rdapAbsent && unreachable:
		return r
	case !served && r.Code != "not_found":
		return r
	case r.Code == "rate_limited" && (unreachable || w.Code == "parse"):
		return r
	}
	return w
}

// rdapAnswer tells what an RDAP reply proves beyond its Result.
type rdapAnswer int

const (
	rdapInconclusive rdapAnswer = iota
	rdapRegistered
	rdapAbsent // the registry itself, not the redirecting service, said 404
)

type rdapEntity struct {
	Roles      []string
	VcardArray []json.RawMessage
	Card       json.RawMessage `json:"jscontact_card"`
	Handle     string
}

// name prefers a display name, then an organization, then the handle.
func (e rdapEntity) name() string {
	org := ""
	if len(e.VcardArray) > 1 {
		var fields [][]any
		if json.Unmarshal(e.VcardArray[1], &fields) == nil {
			for _, f := range fields {
				if len(f) < 4 {
					continue
				}
				v, _ := f[3].(string)
				if f[0] == "fn" && v != "" {
					return v
				}
				if f[0] == "org" && org == "" {
					org = v
				}
			}
		}
	}
	// JSContact (RFC 9553), used by KRNIC instead of jCard.
	var card struct {
		Name          struct{ Full string }
		Organizations map[string]struct{ Name string }
	}
	if json.Unmarshal(e.Card, &card) == nil {
		if card.Name.Full != "" {
			return card.Name.Full
		}
		for _, id := range slices.Sorted(maps.Keys(card.Organizations)) {
			if org == "" {
				org = card.Organizations[id].Name
			}
		}
	}
	if org != "" {
		return org
	}
	return e.Handle
}

func (c *Checker) rdap(ctx context.Context, d string) (Result, rdapAnswer) {
	r := Result{Source: "rdap", Code: "parse"}
	base, authoritative := c.rdapBase(ctx, d)
	if base == "" {
		r.Code = "not_found"
		return r, rdapInconclusive
	}
	req, e := http.NewRequestWithContext(ctx, "GET", base+"/"+d, nil)
	if e != nil {
		return r, rdapInconclusive
	}
	req.Header.Set("Accept", "application/rdap+json, application/json")
	req.Header.Set("User-Agent", "GeekDomainWatch/1.0")
	resp, e := c.rdapGet(req)
	if e != nil {
		r = failed(e)
		r.Source = "rdap"
		return r, rdapInconclusive
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
	case 429:
		r.Code = "rate_limited"
		r.RetryAfter = ceilSeconds(retryAfter(resp.Header.Get("Retry-After"), time.Now()))
		return r, rdapInconclusive
	case 404:
		// Broken web servers answer every path with an HTML 404 page, which
		// says nothing about the domain. Real RDAP 404 replies use JSON.
		if mt, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); mt == "text/html" {
			r.Code = "other"
			return r, rdapInconclusive
		}
		r.Code = "not_found"
		// The parent registry does not know names in separately run zones.
		if authoritative || resp.Request.URL.Host != req.URL.Host && zoneWHOIS(d) == "" {
			return r, rdapAbsent
		}
		return r, rdapInconclusive
	default:
		r.Code = "other"
		return r, rdapInconclusive
	}
	b, e := read(resp.Body, 1<<20)
	if e != nil {
		r.Code = classify(e, "network")
		return r, rdapInconclusive
	}
	var data struct {
		ObjectClassName, LdhName, UnicodeName string

		Status   []string
		Events   []struct{ EventAction, EventDate string }
		Entities []rdapEntity
		Redacted []struct {
			Name struct{ Type, Description string }
		}
	}
	if json.Unmarshal(b, &data) != nil {
		return r, rdapInconclusive
	}
	name := data.LdhName
	if name == "" {
		name = data.UnicodeName
	}
	if name != "" && !sameName(name, d) {
		return r, rdapInconclusive
	}
	r.Code = "no_expiry"
	dated := false
	// "registrar expiration" and ISNIC's "soft expiration" only fill in for a
	// missing registry date.
	best := 0
	for _, event := range data.Events {
		rank := 0
		switch strings.ToLower(event.EventAction) {
		case "expiration", "expiry":
			rank = 2
		case "registrar expiration", "soft expiration":
			rank = 1
		}
		dated = dated || rank > 0
		if dt, ok := date(event.EventDate); ok && rank > 0 && rank >= best {
			best = rank
			r.Expiry = dt.Unix()
			r.Code = ""
		}
	}
	for _, entity := range data.Entities {
		if slices.Contains(entity.Roles, "registrar") {
			r.Registrar = entity.name()
			break
		}
	}
	if data.ObjectClassName != "domain" || name == "" || slices.ContainsFunc(data.Status, inactive) {
		return r, rdapInconclusive
	}
	// An unreadable date is a parsing gap, not a withheld one.
	if dated {
		return r, rdapRegistered
	}
	hidden := withheld[policyTLD(d)] != nil
	for _, v := range data.Redacted {
		n := strings.ToLower(v.Name.Type + " " + v.Name.Description)
		hidden = hidden || strings.Contains(n, "expiration date") || strings.Contains(n, "expiry date")
	}
	if hidden {
		return Result{Source: SourceUnpublished, Registrar: r.Registrar}, rdapRegistered
	}
	return r, rdapRegistered
}

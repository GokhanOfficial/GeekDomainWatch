package checker

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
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
}

type record struct {
	host  string
	until time.Time
}

type Checker struct {
	backoff   BackoffStore
	gates     map[string]*gate
	clean     time.Time
	discovery singleflight.Group
	base      string
	client    *http.Client
	dial      ssrf.DialFunc
	roots     *x509.CertPool
	mu        sync.Mutex
	servers   map[string]record
	query     func(context.Context, string, string) (string, error)
}

func New() *Checker {
	c := &Checker{base: "https://rdap.org/domain", client: ssrf.Client(), dial: ssrf.DialContext, servers: map[string]record{}}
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
	}
	return def
}

var errLimit = errors.New("response too large")

func read(r io.Reader, limit int64) ([]byte, error) {
	b, e := io.ReadAll(io.LimitReader(r, limit+1))
	if e != nil {
		return nil, e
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
	r := c.rdap(ctx, d)
	if r.Expiry != 0 {
		return r
	}
	w := c.whois(ctx, d)
	w.Source = "whois"
	if w.Code != "" && r.Code == "rate_limited" && (w.Code == "network" || w.Code == "timeout" || w.Code == "parse") {
		return r
	}
	return w
}

func (c *Checker) rdap(ctx context.Context, d string) Result {
	r := Result{Source: "rdap", Code: "parse"}
	req, e := http.NewRequestWithContext(ctx, "GET", c.base+"/"+d, nil)
	if e != nil {
		return r
	}
	req.Header.Set("Accept", "application/rdap+json, application/json")
	req.Header.Set("User-Agent", "GeekDomainWatch/1.0")
	resp, e := c.client.Do(req)
	if e != nil {
		r.Code = classify(e, "network")
		return r
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
	case 429:
		r.Code = "rate_limited"
		return r
	case 404:
		r.Code = "not_found"
		return r
	default:
		r.Code = "other"
		return r
	}
	b, e := read(resp.Body, 1<<20)
	if e != nil {
		r.Code = classify(e, "network")
		return r
	}
	var data struct {
		Events   []struct{ EventAction, EventDate string }
		Entities []struct {
			Roles      []string
			VcardArray []json.RawMessage
			Handle     string
		}
	}
	if json.Unmarshal(b, &data) != nil {
		return r
	}
	r.Code = "no_expiry"
	for _, event := range data.Events {
		switch strings.ToLower(event.EventAction) {
		case "expiration", "expiry":
			if dt, ok := date(event.EventDate); ok {
				r.Expiry = dt.Unix()
				r.Code = ""
			}
		}
	}
	for _, entity := range data.Entities {
		for _, role := range entity.Roles {
			if role != "registrar" {
				continue
			}
			r.Registrar = entity.Handle
			if len(entity.VcardArray) > 1 {
				var fields [][]any
				if json.Unmarshal(entity.VcardArray[1], &fields) == nil {
					for _, f := range fields {
						if len(f) >= 4 && f[0] == "fn" {
							r.Registrar, _ = f[3].(string)
							return r
						}
					}
				}
			}
		}
	}
	return r
}

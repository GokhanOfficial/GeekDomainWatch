package auth

import (
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/kratos"
)

func TestCSRF(t *testing.T) {
	r := httptest.NewRequest("PATCH", "https://example.com/", nil)
	k := make([]byte, 32)
	r.Header.Set("X-CSRF-Token", Token(k, "s"))
	if Valid(r, k, "s", "https://example.com") {
		t.Fatal("missing origin")
	}
	r.Header.Set("Origin", "https://example.com")
	if !Valid(r, k, "s", "https://example.com") || Valid(r, k, "other", "https://example.com") || Valid(r, k, "s", "http://example.com") {
		t.Fatal("origin/session")
	}
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	if Valid(r, k, "s", "https://example.com") {
		t.Fatal("cross-site")
	}
}

func TestProxyAndLimiter(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "192.0.2.1:42"
	r.Header.Set("X-Forwarded-For", "192.0.2.4")
	r.Header.Set("X-Real-IP", "192.0.2.2")
	trusted := []netip.Prefix{netip.MustParsePrefix("192.0.2.1/32")}
	if IP(r, nil) != "192.0.2.1" || IP(r, trusted) != "192.0.2.2" {
		t.Fatal("untrusted")
	}
	r.Header.Del("X-Real-IP")
	if IP(r, trusted) != "192.0.2.1" {
		t.Fatal("xff")
	}
	var l Limiter
	if l.Wait("domain", 1, time.Minute) != 0 || l.Wait("domain", 1, time.Minute) != 60 || l.Wait("other", 1, time.Minute) != 0 {
		t.Fatal("cooldown")
	}
}

func TestRequireAdmin(t *testing.T) {
	if RequireAdmin(false) == nil || RequireAdmin(true) != nil {
		t.Fatal("role gate")
	}
	r := httptest.NewRequest("GET", "/", nil)
	if _, e := RequireAuth(r, nil); e == nil {
		t.Fatal("missing cookie")
	}
}

func TestKratosStatusMapping(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{{kratos.Unauthorized, 401, "unauthorized"}, {kratos.AAL2, 403, "aal2_required"}, {kratos.Unavailable, 503, "auth_unavailable"}} {
		status, code, login := Challenge(tc.err, "https://auth.example.com/login", "https://example.com/")
		if status != tc.status || code != tc.code {
			t.Fatal(status, code)
		}
		if status == 503 && login != "" || status != 503 && !strings.Contains(login, "return_to=https%3A%2F%2Fexample.com%2F") || status == 403 && !strings.HasSuffix(login, "&aal=aal2") {
			t.Fatal(login)
		}
	}
}

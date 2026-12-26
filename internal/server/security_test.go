package server

import (
	"database/sql"
	"net/http"
	"testing"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/kratos"
)

func TestSecurityHardening(t *testing.T) {
	v := newEnv(t)

	// [LOW-4] Unauthenticated requests with wrong HTTP methods must still return 401, never 405.
	for _, m := range []string{"DELETE", "PUT", "PATCH"} {
		res := v.request("", m, "/api/v1/admin/users", "")
		if res.code != 401 || res.body["error"] != "unauthorized" {
			t.Fatalf("%s /api/v1/admin/users unauth = %d %v, want 401 unauthorized", m, res.code, res.body)
		}
	}

	// [HIGH-1] DELETE /api/v1/me/data must preserve admin-managed quota overrides.
	me := v.want(200, "", "user", "GET", "/api/v1/me", "")
	uid := me.body["kratos_id"].(string)
	v.want(200, "", "admin", "PATCH", "/api/v1/admin/users/"+uid, `{"domain_limit_override":2,"target_limit_override":3}`)
	v.want(201, "", "user", "POST", "/api/v1/domains", `{"input":"example.com","monitor_ssl":true}`)
	v.want(204, "", "user", "DELETE", "/api/v1/me/data", `{"confirm":"DELETE"}`)
	me = v.want(200, "", "user", "GET", "/api/v1/me", "")
	if int(me.body["domain_count"].(float64)) != 0 {
		t.Fatalf("domain_count after delete = %v, want 0", me.body["domain_count"])
	}
	if int(me.body["domain_limit"].(float64)) != 2 || int(me.body["target_limit"].(float64)) != 3 {
		t.Fatalf("admin overrides lost after DELETE /me/data: domain_limit=%v target_limit=%v", me.body["domain_limit"], me.body["target_limit"])
	}

	// [LOW-2] Logout rejects logout_url pointing to an unexpected host or containing userinfo.
	v.kratos.mu.Lock()
	v.kratos.logout = "https://evil.example.net/steal"
	v.kratos.mu.Unlock()
	out := v.want(200, "", "user", "POST", "/api/v1/auth/logout", "")
	if out.body["logout_url"] != "https://id.example.com/self-service/logout/browser" {
		t.Fatalf("unexpected logout_url accepted: %v", out.body["logout_url"])
	}

	// [LOW-1] Persistent failed_attempts burns email verification token after 5 wrong guesses.
	if e := v.s.Issue(uid, "email_verify", "654321", "alerts@example.net", time.Now().Unix()+900); e != nil {
		t.Fatalf("issue token: %v", e)
	}
	for range 5 {
		if e := v.s.Confirm(uid, "000000"); e != sql.ErrNoRows {
			t.Fatalf("wrong code = %v, want ErrNoRows", e)
		}
	}
	if e := v.s.Confirm(uid, "654321"); e != sql.ErrNoRows {
		t.Fatalf("burned token still succeeded: %v", e)
	}

	// [LOW-3] Empty verifiable_addresses[].via must not grant email verification or admin fallback.
	id := kratos.Identity{ID: "u-via"}
	id.Traits.Email = "admin@example.com"
	id.Addresses = []kratos.Address{{Value: "admin@example.com", Verified: true, Via: ""}}
	if id.Verified() || id.Admin("admin", []string{"admin@example.com"}) {
		t.Fatal("empty via unexpectedly trusted")
	}

	// Authenticated wrong method with missing CSRF still hits CSRF first (use admin since user just logged out).
	res := v.request("admin", "DELETE", "/api/v1/admin/users", "", func(r *http.Request) {
		r.Header.Del("X-CSRF-Token")
	})
	if res.code != 403 || res.body["error"] != "csrf_invalid" {
		t.Fatalf("auth bad csrf wrong method = %d %v, want 403 csrf_invalid", res.code, res.body)
	}
}

package server

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
)

const (
	domainKeys = "id name registrar manual_expiry manual_registrar expires_at remaining_days expiry_source last_checked_at next_check_at fail_count last_error notify_paused custom_domain_days custom_ssl_days effective_domain_days effective_ssl_days notes created_at ssl_targets"
	targetKeys = "id host port expires_at remaining_days issuer cert_covers_host chain_trusted last_checked_at fail_count last_error"
	noticeKeys = "id domain_id domain_name target_id target_host target_port kind channel threshold_days expires_at status attempts last_error created_at sent_at"
)

func TestSessionChecks(t *testing.T) {
	v := newEnv(t)
	for _, path := range []string{"/api/v1/me", "/api/v1/domains", "/api/v1/admin/users", "/api/v1/unknown"} {
		res := v.want(401, "unauthorized", "", "GET", path, "")
		login, _ := url.Parse(res.body["login_url"].(string))
		if login.Host != "auth.example.com" || login.Query().Get("return_to") != origin {
			t.Fatal(res.raw)
		}
	}
	v.want(401, "unauthorized", "stale", "POST", "/api/v1/domains", `{}`)
	res := v.want(403, "aal2_required", "aal1", "GET", "/api/v1/me", "")
	if !strings.HasSuffix(res.body["login_url"].(string), "&aal=aal2") {
		t.Fatal(res.raw)
	}
	v.want(401, "unauthorized", "off", "GET", "/api/v1/me", "")
	v.want(404, "not_found", "user", "GET", "/api/v1/unknown", "")

	res = v.want(200, "", "user", "GET", "/api/v1/me", "")
	for header, value := range map[string]string{"X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY", "Referrer-Policy": "no-referrer", "Cache-Control": "no-store", "Content-Type": "application/json"} {
		if res.header.Get(header) != value {
			t.Fatal(header, res.header.Get(header))
		}
	}
	if !strings.Contains(res.header.Get("Content-Security-Policy"), "default-src 'self'") {
		t.Fatal("csp")
	}

	for name, break_ := range map[string]func(*http.Request){
		"token":      func(r *http.Request) { r.Header.Del("X-CSRF-Token") },
		"wrong":      func(r *http.Request) { r.Header.Set("X-CSRF-Token", "00") },
		"origin":     func(r *http.Request) { r.Header.Set("Origin", "https://evil.example.org") },
		"no origin":  func(r *http.Request) { r.Header.Del("Origin") },
		"cross site": func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
	} {
		for _, m := range []string{"POST /api/v1/domains", "PATCH /api/v1/me/preferences", "PUT /api/v1/admin/settings/general", "DELETE /api/v1/me/data"} {
			method, path, _ := strings.Cut(m, " ")
			res := v.request("admin", method, path, `{}`, break_)
			if res.code != 403 || res.body["error"] != "csrf_invalid" {
				t.Fatal(name, m, res.code, res.raw)
			}
		}
	}

	v.kratos.mu.Lock()
	v.kratos.down = true
	v.kratos.mu.Unlock()
	res = v.want(503, "auth_unavailable", "fresh-cookie", "GET", "/api/v1/me", "")
	if _, ok := res.body["login_url"]; ok {
		t.Fatal("503 must not redirect")
	}
}

func TestProfile(t *testing.T) {
	v := newEnv(t)
	me := v.want(200, "", "user", "GET", "/api/v1/me", "")
	keys(t, me.body, "kratos_id kratos_email kratos_email_verified display_name timezone locale is_admin csrf_token auth_urls domain_count domain_limit target_limit telegram_bot_configured telegram_bot_username smtp_configured")
	if me.body["kratos_id"] != "u1" || me.body["kratos_email_verified"] != true || me.body["display_name"] != "Test u1" || me.body["is_admin"] != false ||
		me.body["domain_limit"] != 25.0 || me.body["target_limit"] != 20.0 || me.body["telegram_bot_configured"] != false || me.body["smtp_configured"] != false ||
		jsonText(me.body["auth_urls"]) != `{"login_url":"https://auth.example.com/login","settings_url":"https://auth.example.com/settings"}` || len(me.body["csrf_token"].(string)) != 64 {
		t.Fatal(me.raw)
	}
	if v.want(200, "", "admin", "GET", "/api/v1/me", "").body["is_admin"] != true {
		t.Fatal("admin role")
	}

	res := v.want(200, "", "user", "PATCH", "/api/v1/me/preferences", `{"timezone":"Europe/Istanbul","locale":"en"}`)
	if res.raw != "{\"locale\":\"en\",\"timezone\":\"Europe/Istanbul\"}\n" {
		t.Fatal(res.raw)
	}
	for _, body := range []string{`{"timezone":"Mars/Base","locale":"tr"}`, `{"timezone":"Local","locale":"tr"}`, `{"timezone":"","locale":"tr"}`, `{"timezone":"UTC","locale":"de"}`, `{"nope":1}`, `{`, ``, `{} {}`, `{"locale":"` + strings.Repeat("a", maxBody) + `"}`} {
		v.want(400, "invalid_input", "user", "PATCH", "/api/v1/me/preferences", body)
	}
	if v.want(200, "", "user", "GET", "/api/v1/me", "").body["timezone"] != "Europe/Istanbul" {
		t.Fatal("not stored")
	}

	// Self-service deletion removes every row; the next read starts over.
	v.want(201, "", "user", "POST", "/api/v1/domains", `{"input":"example.com","monitor_ssl":true}`)
	v.want(400, "invalid_input", "user", "DELETE", "/api/v1/me/data", `{"confirm":"delete"}`)
	v.want(204, "", "user", "DELETE", "/api/v1/me/data", `{"confirm":"DELETE"}`)
	var n int
	v.s.QueryRow("SELECT (SELECT count(*) FROM domains)+(SELECT count(*) FROM ssl_targets)").Scan(&n)
	me = v.want(200, "", "user", "GET", "/api/v1/me", "")
	if n != 0 || me.body["domain_count"] != 0.0 || me.body["timezone"] != "UTC" {
		t.Fatal(n, me.raw)
	}
}

func TestLogout(t *testing.T) {
	v := newEnv(t)
	for _, c := range []struct{ cookie, answer, want string }{
		{"user", "https://id.example.com/self-service/logout?token=abc", "https://id.example.com/self-service/logout?token=abc"},
		{"other", "", "https://id.example.com/self-service/logout/browser"},
		{"admin", "javascript:alert(1)", "https://id.example.com/self-service/logout/browser"},
	} {
		v.kratos.mu.Lock()
		v.kratos.logout = c.answer
		v.kratos.mu.Unlock()
		if got := v.want(200, "", c.cookie, "POST", "/api/v1/auth/logout", "").body["logout_url"]; got != c.want {
			t.Fatal(c.cookie, got)
		}
		v.want(401, "unauthorized", c.cookie, "GET", "/api/v1/me", "")
	}
}

func TestSuspendedAccount(t *testing.T) {
	v := newEnv(t)
	v.want(200, "", "user", "GET", "/api/v1/me", "")
	v.want(200, "", "admin", "GET", "/api/v1/me", "")
	v.exec("UPDATE users SET disabled_at=unixepoch()")
	v.want(403, "account_disabled", "user", "GET", "/api/v1/me", "")
	v.want(403, "account_disabled", "user", "DELETE", "/api/v1/me/data", `{"confirm":"DELETE"}`)
	v.want(200, "", "admin", "GET", "/api/v1/me", "")
}

func TestDomains(t *testing.T) {
	v := newEnv(t)
	res := v.want(201, "", "user", "POST", "/api/v1/domains", `{"input":"https://app.example.com/x","monitor_ssl":true,"ssl_port":443,"notes":"prod"}`)
	keys(t, res.body, domainKeys)
	targets := res.body["ssl_targets"].([]any)
	keys(t, targets[0].(map[string]any), targetKeys)
	if res.body["name"] != "example.com" || len(targets) != 2 || res.body["expires_at"] != nil || res.body["remaining_days"] != nil ||
		res.body["last_checked_at"] != nil || res.body["custom_domain_days"] != nil || jsonText(res.body["effective_ssl_days"]) != "[30,14,7,3,1]" ||
		res.body["next_check_at"].(float64) < float64(time.Now().Unix()-5) || targets[0].(map[string]any)["cert_covers_host"] != nil {
		t.Fatal(res.raw)
	}
	id := v.id(res)
	path := "/api/v1/domains/" + id
	v.want(409, "duplicate", "user", "POST", "/api/v1/domains", `{"input":"www.example.com","monitor_ssl":false}`)
	for _, body := range []string{`{"input":"bad_name","monitor_ssl":false}`, `{"input":"example.org","monitor_ssl":true,"ssl_port":0}`, `{"input":"example.org","monitor_ssl":true,"ssl_port":70000}`, `{"input":"example.org","notes":"` + strings.Repeat("ö", 501) + `"}`, `{"input":"example.org","extra":true}`, `[`} {
		v.want(400, "invalid_input", "user", "POST", "/api/v1/domains", body)
	}

	// Another account sees and changes nothing.
	v.want(200, "", "other", "GET", "/api/v1/me", "")
	for _, c := range []struct{ method, path, body string }{
		{"GET", path, ""}, {"GET", path + "/logs", ""}, {"PATCH", path, `{"notes":"x"}`}, {"DELETE", path, ""},
		{"POST", path + "/check", ""}, {"POST", path + "/targets", `{"host":"example.com","port":444}`}, {"DELETE", path + "/targets/1", ""},
		{"GET", "/api/v1/domains/abc", ""},
	} {
		v.want(404, "not_found", "other", c.method, c.path, c.body)
	}
	if v.want(200, "", "other", "GET", "/api/v1/domains", "").body["total"] != 0.0 {
		t.Fatal("leak")
	}

	bulk := v.want(200, "", "user", "POST", "/api/v1/domains/bulk", `{"inputs":["https://example.org","www.example.com","bad_name"],"monitor_ssl":true,"ssl_port":8443}`)
	results := bulk.body["results"].([]any)
	added := results[0].(map[string]any)
	if added["status"] != "added" || added["name"] != "example.org" || added["domain_id"] == nil ||
		jsonText(results[1]) != `{"error":"duplicate","input":"www.example.com","status":"skipped"}` ||
		jsonText(results[2]) != `{"error":"invalid_input","input":"bad_name","status":"error"}` {
		t.Fatal(bulk.raw)
	}
	for _, body := range []string{`{"inputs":[]}`, `{"inputs":[` + strings.Repeat(`"a.com",`, 100) + `"b.com"]}`, `{"inputs":["a.com"],"monitor_ssl":true,"ssl_port":0}`} {
		v.want(400, "invalid_input", "user", "POST", "/api/v1/domains/bulk", body)
	}
	v.want(201, "", "user", "POST", "/api/v1/domains", `{"input":"example.net","monitor_ssl":false}`)

	now := time.Now().Unix()
	v.exec("UPDATE domains SET expires_at=? WHERE name='example.org'", now+5*86400-60)
	v.exec("UPDATE domains SET expires_at=?,last_error='timeout' WHERE name='example.com'", now+200*86400)
	v.exec("UPDATE domains SET expires_at=? WHERE name='example.net'", now-86400)
	names := func(query string) string {
		res := v.want(200, "", "user", "GET", "/api/v1/domains"+query, "")
		out := []string{}
		for _, item := range res.body["items"].([]any) {
			out = append(out, item.(map[string]any)["name"].(string))
		}
		return strings.Join(out, " ")
	}
	for query, want := range map[string]string{
		"":                       "example.net example.org example.com",
		"?sort=name":             "example.com example.net example.org",
		"?sort=created":          "example.net example.org example.com",
		"?status=expired":        "example.net",
		"?status=expiring":       "example.org",
		"?status=error":          "example.com",
		"?status=paused":         "",
		"?status=all&q=APP.EXAM": "example.com",
		"?q=prod":                "example.com",
		"?page=2&page_size=2":    "example.com",
		"?page=9":                "",
		"?page_size=100":         "example.net example.org example.com",
	} {
		if got := names(query); got != want {
			t.Fatal(query, got)
		}
	}
	list := v.want(200, "", "user", "GET", "/api/v1/domains?page_size=1", "")
	if list.body["total"] != 3.0 || list.body["page"] != 1.0 || list.body["page_size"] != 1.0 ||
		jsonText(list.body["summary"]) != `{"errors":1,"expired":1,"expiring_soon":1,"ssl_issues":0,"total_domains":3}` {
		t.Fatal(list.raw)
	}
	if res := v.want(200, "", "other", "GET", "/api/v1/domains", ""); !strings.Contains(res.raw, `"items":[]`) {
		t.Fatal(res.raw)
	}
	for _, query := range []string{"?page=0", "?page=x", "?page_size=0", "?page_size=101", "?status=nope", "?sort=nope"} {
		v.want(400, "invalid_input", "user", "GET", "/api/v1/domains"+query, "")
	}

	v.want(204, "", "user", "DELETE", path, "")
	v.want(404, "not_found", "user", "GET", path, "")
	v.want(404, "not_found", "user", "DELETE", path, "")
}

func TestDomainPatch(t *testing.T) {
	v := newEnv(t)
	id := v.id(v.want(201, "", "user", "POST", "/api/v1/domains", `{"input":"example.com","monitor_ssl":true,"notes":"keep"}`))
	path := "/api/v1/domains/" + id
	res := v.want(200, "", "user", "PATCH", path, `{"custom_domain_days":[1,30,7],"custom_ssl_days":[3,14]}`)
	if jsonText(res.body["custom_domain_days"]) != "[30,7,1]" || jsonText(res.body["effective_domain_days"]) != "[30,7,1]" ||
		jsonText(res.body["effective_ssl_days"]) != "[14,3]" || res.body["notes"] != "keep" || res.body["notify_paused"] != false {
		t.Fatal(res.raw)
	}
	for _, threshold := range []int{30, 7} {
		v.exec("INSERT INTO notifications(user_id,domain_id,kind,channel,subject_key,expiry_day,expires_at,threshold_days,status,next_attempt_at,created_at) VALUES('u1',?,'domain','email','d:1','2030-01-01',1,?,'pending',0,1)", id, threshold)
	}
	// An absent field keeps the override; the threshold that was removed loses its pending alert.
	res = v.want(200, "", "user", "PATCH", path, `{"custom_domain_days":[7],"notify_paused":true}`)
	var left string
	v.s.QueryRow("SELECT group_concat(threshold_days) FROM notifications").Scan(&left)
	if left != "7" || jsonText(res.body["custom_ssl_days"]) != "[14,3]" || res.body["notify_paused"] != true || res.body["notes"] != "keep" {
		t.Fatal(left, res.raw)
	}
	res = v.want(200, "", "user", "PATCH", path, `{"custom_domain_days":null,"notes":""}`)
	if res.body["custom_domain_days"] != nil || jsonText(res.body["effective_domain_days"]) != "[90,30,14,7,3,1]" ||
		jsonText(res.body["custom_ssl_days"]) != "[14,3]" || res.body["notes"] != "" || res.body["notify_paused"] != true {
		t.Fatal(res.raw)
	}
	for _, body := range []string{`{"custom_ssl_days":[]}`, `{"custom_ssl_days":[0]}`, `{"custom_ssl_days":[366]}`, `{"custom_ssl_days":[3,3]}`, `{"custom_ssl_days":[null]}`,
		`{"custom_ssl_days":[13,12,11,10,9,8,7,6,5,4,3,2,1]}`, `{"notify_paused":null}`, `{"notes":null}`, `{"name":"example.org"}`,
		`{"notes":"changed","custom_domain_days":[400]}`} {
		v.want(400, "invalid_input", "user", "PATCH", path, body)
	}
	res = v.want(200, "", "user", "PATCH", path, `{}`)
	if res.body["notes"] != "" || jsonText(res.body["custom_ssl_days"]) != "[14,3]" {
		t.Fatal("partial write", res.raw)
	}
}

func TestTargetsChecksAndDetail(t *testing.T) {
	v := newEnv(t)
	id := v.id(v.want(201, "", "user", "POST", "/api/v1/domains", `{"input":"example.com","monitor_ssl":false}`))
	path := "/api/v1/domains/" + id

	res := v.want(201, "", "user", "POST", path+"/targets", `{"host":"api.example.com","port":8443}`)
	keys(t, res.body, targetKeys)
	target := v.id(res)
	v.want(409, "duplicate", "user", "POST", path+"/targets", `{"host":"API.example.com.","port":8443}`)
	v.want(400, "invalid_input", "user", "POST", path+"/targets", `{"host":"example.org","port":443}`)
	v.want(400, "invalid_input", "user", "POST", path+"/targets", `{"host":"example.com","port":0}`)

	v.exec("UPDATE domains SET expires_at=unixepoch()+864000,last_checked_at=unixepoch()-5,next_check_at=unixepoch()+1000")
	// A recent check reports the rest of the 60 second window.
	wait := v.want(429, "rate_limited", "user", "POST", path+"/check", "")
	secs := wait.body["details"].(map[string]any)["retry_after_secs"].(float64)
	if secs < 50 || secs > 55 || wait.header.Get("Retry-After") == "" {
		t.Fatal(wait.raw)
	}
	v.exec("UPDATE domains SET last_checked_at=unixepoch()-61")
	if res = v.want(202, "", "user", "POST", path+"/check", ""); res.body["status"] != "queued" {
		t.Fatal(res.raw)
	}
	wait = v.want(429, "rate_limited", "user", "POST", path+"/check", "")
	if wait.body["details"].(map[string]any)["retry_after_secs"] != 60.0 {
		t.Fatal(wait.raw)
	}

	v.exec("INSERT INTO check_logs(domain_id,target_id,kind,status,source,error_code,checked_at) VALUES(?,?,'ssl','error','tls','timeout',?)", id, target, 100)
	for i := range 25 {
		v.exec("INSERT INTO check_logs(domain_id,kind,status,checked_at) VALUES(?,'domain','ok',?)", id, 1000+i)
		v.exec("INSERT INTO notifications(user_id,domain_id,target_id,kind,channel,subject_key,expiry_day,expires_at,threshold_days,status,next_attempt_at,created_at) VALUES('u1',?,?,'ssl','telegram','t:1',?,1,7,'sent',0,?)", id, target, strconv.Itoa(i), 1000+i)
	}
	v.exec("INSERT INTO notifications(user_id,domain_id,kind,channel,subject_key,expiry_day,expires_at,threshold_days,status,next_attempt_at,created_at) VALUES('u1',?,'domain','email','d:1','x',1,7,'failed',0,9999)", id)
	res = v.want(200, "", "user", "GET", path, "")
	keys(t, res.body, domainKeys+" check_logs notifications")
	logs, notices := res.body["check_logs"].([]any), res.body["notifications"].([]any)
	keys(t, logs[0].(map[string]any), "id target_id kind status source expires_at error_code duration_ms checked_at")
	first, second := notices[0].(map[string]any), notices[1].(map[string]any)
	keys(t, first, noticeKeys)
	if len(logs) != 20 || len(notices) != 20 || logs[0].(map[string]any)["checked_at"] != 1024.0 ||
		first["domain_name"] != "example.com" || first["target_id"] != nil || first["target_host"] != nil || first["target_port"] != nil ||
		second["target_host"] != "api.example.com" || second["target_port"] != 8443.0 {
		t.Fatal(res.raw)
	}
	if n := len(v.want(200, "", "user", "GET", path+"/logs", "").body["items"].([]any)); n != 26 {
		t.Fatal(n)
	}

	history := v.want(200, "", "user", "GET", "/api/v1/notifications?channel=telegram&status=sent&domain_id="+id+"&page=2&page_size=10", "")
	items := history.body["items"].([]any)
	if history.body["total"] != 25.0 || history.body["page"] != 2.0 || len(items) != 10 || items[0].(map[string]any)["created_at"] != 1014.0 {
		t.Fatal(history.raw)
	}
	if v.want(200, "", "user", "GET", "/api/v1/notifications?page_size=100", "").body["total"] != 26.0 {
		t.Fatal("total")
	}
	v.want(200, "", "other", "GET", "/api/v1/me", "")
	if res := v.want(200, "", "other", "GET", "/api/v1/notifications?domain_id="+id, ""); !strings.Contains(res.raw, `"items":[]`) {
		t.Fatal(res.raw)
	}
	for _, query := range []string{"channel=sms", "status=x", "domain_id=x", "page_size=101"} {
		v.want(400, "invalid_input", "user", "GET", "/api/v1/notifications?"+query, "")
	}

	v.want(204, "", "user", "DELETE", path+"/targets/"+target, "")
	v.want(404, "not_found", "user", "DELETE", path+"/targets/"+target, "")
	if res = v.want(200, "", "user", "GET", path, ""); !strings.Contains(res.raw, `"ssl_targets":[]`) {
		t.Fatal(res.raw)
	}
}

func TestQuotasAndRateLimits(t *testing.T) {
	v := newEnv(t)
	v.s.Save(db.Settings{"default_domain_limit": "1", "default_target_limit": "1"})
	v.want(409, "quota_exceeded", "user", "POST", "/api/v1/domains", `{"input":"app.example.com","monitor_ssl":true}`)
	id := v.id(v.want(201, "", "user", "POST", "/api/v1/domains", `{"input":"example.com","monitor_ssl":true}`))
	v.want(409, "quota_exceeded", "user", "POST", "/api/v1/domains", `{"input":"example.org"}`)
	v.want(409, "quota_exceeded", "user", "POST", "/api/v1/domains/"+id+"/targets", `{"host":"api.example.com","port":443}`)
	bulk := v.want(200, "", "user", "POST", "/api/v1/domains/bulk", `{"inputs":["example.org","example.com"]}`)
	if !strings.Contains(bulk.raw, `"error":"quota_exceeded"`) || !strings.Contains(bulk.raw, `"error":"duplicate"`) {
		t.Fatal(bulk.raw)
	}

	limited := func(res response) bool {
		if res.code != 429 {
			return false
		}
		if res.body["error"] != "rate_limited" || res.body["details"].(map[string]any)["retry_after_secs"].(float64) < 1 {
			t.Fatal(res.raw)
		}
		return true
	}
	hit := 0
	for range 40 {
		if limited(v.request("user", "POST", "/api/v1/domains", `{"input":"example.net"}`)) {
			hit++
		}
	}
	if hit == 0 {
		t.Fatal("add not limited")
	}

	// The address budget is shared by accounts behind one peer. X-Real-IP counts
	// only from a trusted proxy and X-Forwarded-For never does.
	for i := range 200 {
		v.kratos.mu.Lock()
		v.kratos.users["n"+strconv.Itoa(i)] = identity{id: "n" + strconv.Itoa(i)}
		v.kratos.mu.Unlock()
	}
	next := 0
	add := func(peer, realIP string) response {
		next++
		return v.request("n"+strconv.Itoa(next), "POST", "/api/v1/domains/bulk", `{"inputs":["example.com"]}`, func(r *http.Request) {
			r.RemoteAddr = peer
			r.Header.Set("X-Real-IP", realIP)
			r.Header.Set("X-Forwarded-For", "203.0.113."+strconv.Itoa(next))
		})
	}
	for range 25 {
		if limited(add("198.51.100.1:1000", "203.0.113.200")) {
			t.Fatal("limited too early")
		}
	}
	if !limited(add("198.51.100.1:1000", "203.0.113.201")) {
		t.Fatal("spoofed X-Real-IP escaped the limit")
	}
	for range 26 {
		if limited(add("10.0.0.1:1000", "203.0.113."+strconv.Itoa(next))) {
			t.Fatal("trusted proxy clients share a budget")
		}
	}
}

func TestReadsDoNotSchedule(t *testing.T) {
	v := newEnv(t)
	id := v.id(v.want(201, "", "admin", "POST", "/api/v1/domains", `{"input":"example.com","monitor_ssl":true}`))
	v.exec("UPDATE domains SET next_check_at=12345")
	v.exec("UPDATE ssl_targets SET next_check_at=12345")
	for _, path := range []string{"/api/v1/me", "/api/v1/domains", "/api/v1/domains/" + id, "/api/v1/domains/" + id + "/logs", "/api/v1/notifications", "/api/v1/settings/notifications", "/api/v1/admin/health", "/api/v1/admin/users"} {
		v.want(200, "", "admin", "GET", path, "")
	}
	var n int
	v.s.QueryRow("SELECT (SELECT count(*) FROM domains WHERE next_check_at<>12345)+(SELECT count(*) FROM ssl_targets WHERE next_check_at<>12345)+(SELECT count(*) FROM check_logs)").Scan(&n)
	if n != 0 {
		t.Fatal("a read changed the schedule")
	}
}

func TestManualRegistration(t *testing.T) {
	v := newEnv(t)
	v.want(200, "", "user", "PATCH", "/api/v1/me/preferences", `{"timezone":"Europe/Istanbul","locale":"tr"}`)
	id := v.id(v.want(201, "", "user", "POST", "/api/v1/domains", `{"input":"example.com","monitor_ssl":true}`))
	path := "/api/v1/domains/" + id
	v.exec("UPDATE domains SET expiry_source='unpublished',registrar='Public'")
	v.want(404, "not_found", "other", "PATCH", path, `{"manual_registrar":"Wrong"}`)
	for _, body := range []string{`{"manual_expiry":"2030-02-29","notes":"changed"}`, `{"manual_expiry":"2001-02-03","manual_registrar":"  "}`, `{"manual_registrar":"a\nb"}`, `{"manual_registrar":"` + strings.Repeat("x", 201) + `"}`} {
		v.want(400, "invalid_input", "user", "PATCH", path, body)
	}
	r := v.want(200, "", "user", "PATCH", path, `{"manual_expiry":"2032-02-29","manual_registrar":" My Registrar "}`)
	expiry := time.Date(2032, 2, 29, 20, 59, 59, 0, time.UTC).Unix()
	if r.body["expires_at"] != float64(expiry) || r.body["expiry_source"] != "manual" || r.body["manual_expiry"] != "2032-02-29" || r.body["registrar"] != "My Registrar" || r.body["notes"] != "" {
		t.Fatal(r.raw)
	}
	v.exec("UPDATE domains SET expiry_source='rdap',expires_at=2200000000, registrar='Public 2'")
	v.exec("INSERT INTO notifications(user_id,domain_id,kind,channel,subject_key,expiry_day,expires_at,threshold_days,status,next_attempt_at,created_at) VALUES('u1',?,'domain','email','d:1','2032-02-29',?,1,'pending',0,1)", id, expiry)
	r = v.want(200, "", "user", "PATCH", path, `{"manual_registrar":null}`)
	if r.body["expires_at"] != float64(expiry) || r.body["registrar"] != "Public 2" || r.body["manual_registrar"] != nil {
		t.Fatal(r.raw)
	}
	var n int
	if err := v.s.QueryRow("SELECT count(*) FROM notifications").Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	r = v.want(200, "", "user", "PATCH", path, `{"manual_expiry":null}`)
	if r.body["expires_at"] != 2200000000.0 || r.body["expiry_source"] != "rdap" || r.body["manual_expiry"] != nil {
		t.Fatal(r.raw)
	}
	if err := v.s.QueryRow("SELECT count(*) FROM notifications").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestManualExpiryFollowsTimezone(t *testing.T) {
	v := newEnv(t)
	zone := func(name string) {
		t.Helper()
		v.want(200, "", "user", "PATCH", "/api/v1/me/preferences", `{"timezone":"`+name+`","locale":"tr"}`)
	}
	zone("America/Sao_Paulo")
	id := v.id(v.want(201, "", "user", "POST", "/api/v1/domains", `{"input":"example.com","monitor_ssl":true}`))
	other := v.id(v.want(201, "", "other", "POST", "/api/v1/domains", `{"input":"example.com","monitor_ssl":false}`))
	path := "/api/v1/domains/" + id
	// Midnight does not exist on this day in this zone.
	if r := v.want(200, "", "user", "PATCH", path, `{"manual_expiry":"2018-11-04"}`); r.body["manual_expiry"] != "2018-11-04" {
		t.Fatal(r.raw)
	}
	zone("America/New_York")
	r := v.want(200, "", "user", "PATCH", path, `{"manual_expiry":"2032-02-29"}`)
	before := time.Date(2032, 3, 1, 4, 59, 59, 0, time.UTC).Unix()
	if r.body["expires_at"] != float64(before) {
		t.Fatal(r.raw)
	}
	v.want(200, "", "other", "PATCH", "/api/v1/domains/"+other, `{"manual_expiry":"2032-02-29"}`)
	add := func(uid, domain, kind, status string, days int) {
		v.exec("INSERT INTO notifications(user_id,domain_id,kind,channel,subject_key,expiry_day,expires_at,threshold_days,status,next_attempt_at,created_at) VALUES(?,?,?,'email',?,'x',?,?,?,0,1)", uid, domain, kind, kind+domain, before, days, status)
	}
	add("u1", id, "domain", "pending", 1)
	add("u1", id, "domain", "sent", 7)
	add("u1", id, "ssl", "pending", 1)
	add("u2", other, "domain", "pending", 1)

	left := func(want int) {
		t.Helper()
		var n int
		if err := v.s.QueryRow("SELECT count(*) FROM notifications").Scan(&n); err != nil || n != want {
			t.Fatal(n, err)
		}
	}
	// Saving only the language sends the unchanged zone along.
	zone("America/New_York")
	left(4)
	zone("Asia/Tokyo")
	left(3)
	r = v.want(200, "", "user", "GET", path, "")
	if r.body["manual_expiry"] != "2032-02-29" || r.body["expires_at"] != float64(time.Date(2032, 2, 29, 14, 59, 59, 0, time.UTC).Unix()) {
		t.Fatal(r.raw)
	}
	r = v.want(200, "", "other", "GET", "/api/v1/domains/"+other, "")
	if r.body["expires_at"] != float64(time.Date(2032, 2, 29, 23, 59, 59, 0, time.UTC).Unix()) {
		t.Fatal("other account changed", r.raw)
	}
	v.want(200, "", "user", "PATCH", path, `{"manual_expiry":null}`)
	zone("UTC")
	if r = v.want(200, "", "user", "GET", path, ""); r.body["manual_expiry"] != nil || r.body["expires_at"] != nil {
		t.Fatal(r.raw)
	}
}

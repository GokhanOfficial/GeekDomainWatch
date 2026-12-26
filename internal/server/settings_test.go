package server

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
)

const settingsKeys = "telegram_enabled telegram_linked telegram_username telegram_linked_at telegram_blocked telegram_bot_configured telegram_bot_username email_enabled email_mode kratos_email kratos_email_verified custom_email custom_email_verified smtp_configured default_domain_days default_ssl_days"

func TestNotificationSettings(t *testing.T) {
	v := newEnv(t)
	const path = "/api/v1/settings/notifications"
	res := v.want(200, "", "user", "GET", path, "")
	keys(t, res.body, settingsKeys)
	if res.body["telegram_linked_at"] != nil || res.body["email_mode"] != "kratos" || res.body["telegram_enabled"] != false || jsonText(res.body["default_domain_days"]) != "[90,30,14,7,3,1]" {
		t.Fatal(res.raw)
	}
	v.want(409, "telegram_not_linked", "user", "PATCH", path, `{"telegram_enabled":true}`)
	v.want(409, "email_not_verified", "user", "PATCH", path, `{"email_mode":"custom"}`)
	v.want(200, "", "other", "GET", path, "")
	v.want(409, "email_not_verified", "other", "PATCH", path, `{"email_enabled":true}`)
	res = v.want(200, "", "user", "PATCH", path, `{"email_enabled":true,"default_ssl_days":[1,45]}`)
	if res.body["email_enabled"] != true || jsonText(res.body["default_ssl_days"]) != "[45,1]" || jsonText(res.body["default_domain_days"]) != "[90,30,14,7,3,1]" {
		t.Fatal(res.raw)
	}
	res = v.want(200, "", "user", "PATCH", path, `{"default_domain_days":[10]}`)
	if res.body["email_enabled"] != true || jsonText(res.body["default_ssl_days"]) != "[45,1]" || jsonText(res.body["default_domain_days"]) != "[10]" {
		t.Fatal("absent fields changed", res.raw)
	}
	for _, body := range []string{`{"email_enabled":null}`, `{"email_mode":"other"}`, `{"default_ssl_days":[]}`, `{"default_ssl_days":null}`, `{"default_domain_days":[5],"default_ssl_days":[500]}`, `{"telegram_chat_id":5}`} {
		v.want(400, "invalid_input", "user", "PATCH", path, body)
	}
	if res = v.want(200, "", "user", "GET", path, ""); jsonText(res.body["default_domain_days"]) != "[10]" {
		t.Fatal("partial write", res.raw)
	}
	// Losing verification must not lock the threshold editors.
	v.exec("UPDATE user_notification_settings SET email_enabled=1 WHERE user_id='u2'")
	v.want(200, "", "other", "PATCH", path, `{"default_ssl_days":[7]}`)
	v.want(200, "", "other", "PATCH", path, `{"email_enabled":false}`)
}

func TestTelegramFlow(t *testing.T) {
	v := newEnv(t)
	const link, settings, test = "/api/v1/settings/telegram/link", "/api/v1/settings/notifications", "/api/v1/settings/telegram/test"
	v.want(503, "telegram_not_configured", "user", "POST", link, "")
	v.want(409, "telegram_not_linked", "user", "POST", test, "")
	v.configureBot()
	if me := v.want(200, "", "user", "GET", "/api/v1/me", ""); me.body["telegram_bot_configured"] != true || me.body["telegram_bot_username"] != "example_watch_bot" {
		t.Fatal(me.raw)
	}

	res := v.want(200, "", "user", "POST", link, "")
	keys(t, res.body, "deep_link command bot_username expires_at")
	command := res.body["command"].(string)
	token, ok := strings.CutPrefix(command, "/start ")
	if !ok || !strings.HasPrefix(token, "link_") || len(token) > 64 || strings.ContainsAny(token, "+/=") ||
		res.body["deep_link"] != "https://t.me/example_watch_bot?start="+token || res.body["bot_username"] != "example_watch_bot" {
		t.Fatal(res.raw)
	}
	// Pairing runs through the real polling loop.
	v.tg.start(555, command)
	linked := func() response { return v.want(200, "", "user", "GET", settings, "") }
	eventually(t, "pairing", func() bool { return linked().body["telegram_linked"] == true })
	res = linked()
	if res.body["telegram_linked_at"] == nil || res.body["telegram_username"] != "chat_user" || res.body["telegram_blocked"] != false {
		t.Fatal(res.raw)
	}
	v.want(200, "", "user", "PATCH", settings, `{"telegram_enabled":true}`)

	// Re-pairing clears a block and moves the link timestamp.
	v.exec("UPDATE user_notification_settings SET telegram_blocked=1,telegram_linked_at=1 WHERE user_id='u1'")
	v.tg.start(555, v.want(200, "", "user", "POST", link, "").body["command"].(string))
	eventually(t, "re-pairing", func() bool {
		b := linked().body
		return b["telegram_blocked"] == false && b["telegram_linked_at"].(float64) > 1
	})

	v.want(204, "", "user", "POST", test, "")
	v.want(429, "rate_limited", "user", "POST", test, "")

	v.want(204, "", "user", "DELETE", "/api/v1/settings/telegram", "")
	res = linked()
	if res.body["telegram_linked"] != false || res.body["telegram_enabled"] != false || res.body["telegram_linked_at"] != nil || res.body["telegram_username"] != "" {
		t.Fatal(res.raw)
	}
}

func TestTelegramTestFailures(t *testing.T) {
	v := newEnv(t)
	const test = "/api/v1/settings/telegram/test"
	v.want(200, "", "user", "GET", "/api/v1/me", "")
	v.want(200, "", "other", "GET", "/api/v1/me", "")
	v.exec("UPDATE user_notification_settings SET telegram_chat_id=CASE user_id WHEN 'u1' THEN 1 ELSE 2 END")
	v.want(503, "telegram_not_configured", "user", "POST", test, "")
	v.configureBot()
	v.tg.mu.Lock()
	v.tg.sendCode = 403
	v.tg.mu.Unlock()
	res := v.want(502, "telegram_failed", "user", "POST", test, "")
	if strings.Contains(res.raw, "upstream") || strings.Contains(res.raw, goodToken) || !strings.Contains(res.raw, "blocked") {
		t.Fatal(res.raw)
	}
	if v.want(200, "", "user", "GET", "/api/v1/settings/notifications", "").body["telegram_blocked"] != true {
		t.Fatal("block not recorded")
	}
	v.tg.mu.Lock()
	v.tg.sendCode = 500
	v.tg.mu.Unlock()
	res = v.want(502, "telegram_failed", "other", "POST", test, "")
	if strings.Contains(res.raw, "upstream") || strings.Contains(res.raw, goodToken) {
		t.Fatal(res.raw)
	}
	v.want(200, "", "admin", "PUT", "/api/v1/admin/settings/telegram", `{"enabled":false}`)
	v.want(503, "telegram_not_configured", "user", "POST", "/api/v1/settings/telegram/link", "")
}

func TestEmailFlow(t *testing.T) {
	v := newEnv(t)
	const base = "/api/v1/settings/email/"
	const settings = "/api/v1/settings/notifications"
	v.want(503, "smtp_not_configured", "user", "POST", base+"verify-request", `{"email":"alerts@example.net"}`)
	v.want(503, "smtp_not_configured", "user", "POST", base+"test", "")
	v.configureSMTP()
	if v.want(200, "", "user", "GET", "/api/v1/me", "").body["smtp_configured"] != true {
		t.Fatal("smtp flag")
	}
	for _, body := range []string{`{"email":"nope"}`, `{"email":"A <a@example.net>"}`, `{"email":"a@example.net\r\nBcc: b@example.net"}`, `{}`} {
		v.want(400, "invalid_input", "user", "POST", base+"verify-request", body)
	}
	v.want(400, "invalid_code", "user", "POST", base+"verify-confirm", `{"code":"abc"}`)

	res := v.want(202, "", "user", "POST", base+"verify-request", `{"email":" alerts@example.net "}`)
	keys(t, res.body, "expires_at")
	code := v.smtp.code(t)
	wrong := "000000"
	if code == wrong {
		wrong = "000001"
	}
	v.want(400, "invalid_code", "user", "POST", base+"verify-confirm", `{"code":"`+wrong+`"}`)
	v.want(400, "invalid_code", "other", "POST", base+"verify-confirm", `{"code":"`+code+`"}`)
	v.want(204, "", "user", "POST", base+"verify-confirm", `{"code":"`+code+`"}`)
	v.want(400, "invalid_code", "user", "POST", base+"verify-confirm", `{"code":"`+code+`"}`)
	res = v.want(200, "", "user", "GET", settings, "")
	if res.body["custom_email"] != "alerts@example.net" || res.body["custom_email_verified"] != true || res.body["email_mode"] != "custom" || res.body["email_enabled"] != false {
		t.Fatal(res.raw)
	}
	v.want(204, "", "user", "POST", base+"test", "")
	v.want(429, "rate_limited", "user", "POST", base+"test", "")
	v.smtp.mu.Lock()
	last := v.smtp.mail[len(v.smtp.mail)-1]
	v.smtp.mu.Unlock()
	if !strings.Contains(last, "To: alerts@example.net") {
		t.Fatal("wrong recipient")
	}

	// Guessing is bounded and unverified accounts cannot send a test.
	var limited bool
	for range 8 {
		limited = limited || v.request("user", "POST", base+"verify-confirm", `{"code":"111111"}`).code == 429
	}
	if !limited {
		t.Fatal("code guessing unbounded")
	}
	v.want(409, "email_not_verified", "other", "POST", base+"test", "")

	v.smtp.mu.Lock()
	v.smtp.deny = true
	v.smtp.mu.Unlock()
	res = v.want(502, "smtp_failed", "admin", "POST", base+"test", "")
	if strings.Contains(res.raw, "secret-server-detail") || !strings.Contains(res.raw, "smtp_recipient") {
		t.Fatal(res.raw)
	}
	v.want(502, "smtp_failed", "other", "POST", base+"verify-request", `{"email":"x@example.org"}`)
}

func TestEmailCodeLimits(t *testing.T) {
	v := newEnv(t)
	v.configureSMTP()
	request := func(cookie, to string) int {
		return v.request(cookie, "POST", "/api/v1/settings/email/verify-request", `{"email":"`+to+`"}`).code
	}
	for i := range 3 {
		if got := request("user", "victim@example.org"); got != 202 {
			t.Fatal(i, got)
		}
	}
	if request("user", "else@example.org") != 429 {
		t.Fatal("user budget")
	}
	if request("other", "VICTIM@example.org") != 429 {
		t.Fatal("recipient budget")
	}
}

func TestAdminAccess(t *testing.T) {
	v := newEnv(t)
	for _, route := range []string{
		"GET /health", "POST /notifications/retry-failed", "GET /settings/telegram", "PUT /settings/telegram", "POST /settings/telegram/test",
		"GET /settings/smtp", "PUT /settings/smtp", "POST /settings/smtp/test", "GET /settings/general", "PUT /settings/general", "GET /users", "PATCH /users/a1",
	} {
		method, path, _ := strings.Cut(route, " ")
		v.want(403, "forbidden", "user", method, "/api/v1/admin"+path, `{}`)
	}
}

func TestAdminHealthAndRetry(t *testing.T) {
	v := newEnv(t)
	res := v.want(200, "", "admin", "GET", "/api/v1/admin/health", "")
	keys(t, res.body, "total_users active_users total_domains total_ssl_targets notifications_pending notifications_sent notifications_failed worker_heartbeat_age_secs bot_heartbeat_age_secs bot_status health_max_age_secs")
	if res.body["worker_heartbeat_age_secs"] != nil || res.body["bot_heartbeat_age_secs"] != nil || res.body["bot_status"] != "unconfigured" || res.body["health_max_age_secs"] != 300.0 {
		t.Fatal(res.raw)
	}
	id := v.id(v.want(201, "", "user", "POST", "/api/v1/domains", `{"input":"example.com","monitor_ssl":true}`))
	v.want(200, "", "other", "GET", "/api/v1/me", "")
	v.exec("UPDATE users SET disabled_at=1 WHERE kratos_id='u2'")
	v.exec("UPDATE user_notification_settings SET telegram_blocked=1 WHERE user_id='u1'")
	v.s.SetMeta("worker_heartbeat", "1")
	for i, n := range []struct {
		channel, status  string
		attempts, expiry int
	}{{"email", "failed", 1, 1}, {"email", "failed", 10, 1}, {"email", "failed", 1, -1}, {"telegram", "failed", 1, 1}, {"email", "sent", 1, 1}, {"email", "pending", 0, 1}} {
		expires := "unixepoch()+1000"
		if n.expiry < 0 {
			expires = "unixepoch()-700000"
		}
		v.exec(fmt.Sprintf("INSERT INTO notifications(user_id,domain_id,kind,channel,subject_key,expiry_day,expires_at,threshold_days,status,attempts,next_attempt_at,last_error,created_at) VALUES('u1',%s,'domain','%s','d:%s','d',%s,%d,'%s',%d,99999999999,'x',1)", id, n.channel, strconv.Itoa(i), expires, i+1, n.status, n.attempts))
	}
	res = v.want(200, "", "admin", "GET", "/api/v1/admin/health", "")
	if res.body["total_users"] != 3.0 || res.body["active_users"] != 2.0 || res.body["total_domains"] != 1.0 || res.body["total_ssl_targets"] != 1.0 ||
		res.body["notifications_failed"] != 4.0 || res.body["notifications_sent"] != 1.0 || res.body["notifications_pending"] != 1.0 || res.body["worker_heartbeat_age_secs"].(float64) < 1000 {
		t.Fatal(res.raw)
	}
	if res = v.want(200, "", "admin", "POST", "/api/v1/admin/notifications/retry-failed", ""); res.body["retried"] != 1.0 {
		t.Fatal(res.raw)
	}
	var n int
	v.s.QueryRow("SELECT count(*) FROM notifications WHERE status='pending' AND channel='email' AND attempts=1 AND last_error='' AND next_attempt_at<=unixepoch()").Scan(&n)
	if n != 1 {
		t.Fatal("retry rows")
	}
}

func TestAdminBot(t *testing.T) {
	v := newEnv(t)
	const path = "/api/v1/admin/settings/telegram"
	res := v.want(200, "", "admin", "GET", path, "")
	keys(t, res.body, "enabled has_token token_masked bot_username bot_id status last_error last_heartbeat")
	if res.body["has_token"] != false || res.body["status"] != "unconfigured" || res.body["last_heartbeat"] != nil || res.body["bot_id"] != "" {
		t.Fatal(res.raw)
	}
	v.want(503, "telegram_not_configured", "admin", "POST", path+"/test", "")
	v.want(400, "invalid_input", "admin", "PUT", path, `{"enabled":true}`)
	v.want(400, "invalid_input", "admin", "PUT", path, `{}`)
	v.want(400, "invalid_input", "admin", "PUT", path, `{"enabled":true,"clear_token":true}`)
	v.want(400, "invalid_token", "admin", "PUT", path, `{"enabled":true,"bot_token":"nonsense"}`)
	bad := v.want(400, "invalid_token", "admin", "PUT", path, `{"enabled":true,"bot_token":"`+refusedToken+`"}`)
	if strings.Contains(bad.raw, refusedToken) {
		t.Fatal("echoed token")
	}
	v.tg.mu.Lock()
	v.tg.down = true
	v.tg.mu.Unlock()
	v.want(502, "telegram_failed", "admin", "PUT", path, `{"enabled":true,"bot_token":"`+goodToken+`"}`)
	v.tg.mu.Lock()
	v.tg.down = false
	v.tg.mu.Unlock()

	v.configureBot()
	eventually(t, "heartbeat", func() bool { return v.s.Meta("bot_heartbeat") != "" })
	for _, keep := range []string{`{"enabled":true}`, `{"enabled":true,"bot_token":""}`} {
		res = v.want(200, "", "admin", "PUT", path, keep)
		if res.body["has_token"] != true || res.body["token_masked"] != "123456:***gggg" || res.body["bot_id"] != "123456" ||
			res.body["bot_username"] != "example_watch_bot" || res.body["status"] != "running" || res.body["last_heartbeat"] == nil || strings.Contains(res.raw, goodToken) {
			t.Fatal(res.raw)
		}
	}
	settings, _ := db.SettingsOf(v.s)
	if !strings.HasPrefix(settings["telegram_bot_token_enc"], "enc:v1:") {
		t.Fatal("plaintext at rest")
	}
	res = v.want(200, "", "admin", "POST", path+"/test", "")
	if jsonText(res.body) != `{"bot_id":"123456","bot_username":"example_watch_bot","status":"running"}` {
		t.Fatal(res.raw)
	}
	res = v.want(200, "", "admin", "PUT", path, `{"enabled":false,"clear_token":true}`)
	if res.body["has_token"] != false || res.body["token_masked"] != "" || res.body["status"] != "unconfigured" || res.body["bot_username"] != "" {
		t.Fatal(res.raw)
	}
}

func TestAdminSMTPAndGeneral(t *testing.T) {
	v := newEnv(t)
	const smtp = "/api/v1/admin/settings/smtp"
	res := v.want(200, "", "admin", "GET", smtp, "")
	keys(t, res.body, "enabled host port tls_mode username has_password from_address from_name")
	if res.body["enabled"] != false || res.body["port"] != 465.0 || res.body["tls_mode"] != "smtps" || res.body["has_password"] != false {
		t.Fatal(res.raw)
	}
	v.want(503, "smtp_not_configured", "admin", "POST", smtp+"/test", `{"to":"admin@example.com"}`)
	// A disabled, half filled form can be saved.
	v.want(200, "", "admin", "PUT", smtp, `{"enabled":false,"host":"","port":465,"tls_mode":"smtps","username":"","from_address":"","from_name":""}`)
	for _, body := range []string{
		`{}`, `{"enabled":true,"host":"","port":465,"tls_mode":"smtps","from_address":"a@example.com"}`,
		`{"enabled":true,"host":"mail.example.com","port":465,"tls_mode":"ssl","from_address":"a@example.com"}`,
		`{"enabled":true,"host":"mail.example.com","port":99999,"tls_mode":"smtps","from_address":"a@example.com"}`,
		`{"enabled":true,"host":"mail.example.com","port":465,"tls_mode":"smtps","from_address":"nope"}`,
		`{"enabled":true,"host":"mail.example.com","has_password":true}`,
	} {
		v.want(400, "invalid_input", "admin", "PUT", smtp, body)
	}
	body := `{"enabled":true,"host":"mail.example.com","port":587,"tls_mode":"starttls","username":"alerts@example.com","from_address":"alerts@example.com","from_name":"Watch"`
	res = v.want(200, "", "admin", "PUT", smtp, body+`,"password":"hunter2-secret"}`)
	if res.body["has_password"] != true || strings.Contains(res.raw, "hunter2") {
		t.Fatal(res.raw)
	}
	before, _ := db.SettingsOf(v.s)
	for _, keep := range []string{body + `}`, body + `,"password":""}`} {
		res = v.want(200, "", "admin", "PUT", smtp, keep)
		after, _ := db.SettingsOf(v.s)
		if res.body["has_password"] != true || after["smtp_password_enc"] != before["smtp_password_enc"] || strings.Contains(res.raw, "enc:v1") {
			t.Fatal("password lost", res.raw)
		}
	}
	v.configureSMTP()
	v.want(400, "invalid_input", "admin", "POST", smtp+"/test", `{"to":"nope"}`)
	v.want(204, "", "admin", "POST", smtp+"/test", `{"to":"admin@example.com"}`)

	const general = "/api/v1/admin/settings/general"
	const defaults = `{"check_interval_hours":24,"default_domain_limit":25,"default_target_limit":20,"fail_retry_hours":6}`
	if got := jsonText(v.want(200, "", "admin", "GET", general, "").body); got != defaults {
		t.Fatal(got)
	}
	for _, body := range []string{
		`{}`, `{"default_domain_limit":1,"default_target_limit":1,"check_interval_hours":1}`,
		`{"default_domain_limit":10001,"default_target_limit":1,"check_interval_hours":1,"fail_retry_hours":1}`,
		`{"default_domain_limit":1,"default_target_limit":1001,"check_interval_hours":1,"fail_retry_hours":1}`,
		`{"default_domain_limit":1,"default_target_limit":1,"check_interval_hours":169,"fail_retry_hours":1}`,
		`{"default_domain_limit":1,"default_target_limit":1,"check_interval_hours":1,"fail_retry_hours":25}`,
		`{"default_domain_limit":0,"default_target_limit":1,"check_interval_hours":1,"fail_retry_hours":1}`,
		`{"default_domain_limit":1,"default_target_limit":1,"check_interval_hours":1,"fail_retry_hours":1,"x":1}`,
	} {
		v.want(400, "invalid_input", "admin", "PUT", general, body)
	}
	want := `{"check_interval_hours":168,"default_domain_limit":10000,"default_target_limit":1000,"fail_retry_hours":24}`
	if got := jsonText(v.want(200, "", "admin", "PUT", general, want).body); got != jsonText(v.want(200, "", "admin", "GET", general, "").body) || !strings.Contains(got, "10000") {
		t.Fatal(got)
	}
}

func TestAdminUsers(t *testing.T) {
	v := newEnv(t)
	v.want(201, "", "user", "POST", "/api/v1/domains", `{"input":"app.example.com","monitor_ssl":true}`)
	res := v.want(200, "", "admin", "GET", "/api/v1/admin/users", "")
	items := res.body["items"].([]any)
	if len(items) != 2 {
		t.Fatal(res.raw)
	}
	var user map[string]any
	for _, item := range items {
		if m := item.(map[string]any); m["kratos_id"] == "u1" {
			user = m
		}
	}
	keys(t, user, "kratos_id kratos_email display_name domain_count ssl_target_count telegram_linked telegram_enabled email_enabled domain_limit_override target_limit_override disabled_at created_at last_seen_at")
	if user["domain_count"] != 1.0 || user["ssl_target_count"] != 2.0 || user["telegram_linked"] != false || user["email_enabled"] != false || user["disabled_at"] != nil || user["domain_limit_override"] != nil {
		t.Fatal(res.raw)
	}
	const path = "/api/v1/admin/users/u1"
	res = v.want(200, "", "admin", "PATCH", path, `{"disabled":true,"domain_limit_override":50,"target_limit_override":10000}`)
	if res.body["disabled_at"] == nil || res.body["domain_limit_override"] != 50.0 || res.body["target_limit_override"] != 10000.0 {
		t.Fatal(res.raw)
	}
	v.want(403, "account_disabled", "user", "GET", "/api/v1/me", "")
	res = v.want(200, "", "admin", "PATCH", path, `{"domain_limit_override":null}`)
	if res.body["disabled_at"] == nil || res.body["domain_limit_override"] != nil || res.body["target_limit_override"] != 10000.0 {
		t.Fatal("absent vs null", res.raw)
	}
	if res = v.want(200, "", "admin", "PATCH", path, `{"disabled":false}`); res.body["disabled_at"] != nil || res.body["target_limit_override"] != 10000.0 {
		t.Fatal(res.raw)
	}
	if v.want(200, "", "user", "GET", "/api/v1/me", "").body["target_limit"] != 10000.0 {
		t.Fatal("override not effective")
	}
	for _, body := range []string{`{"disabled":null}`, `{"domain_limit_override":0}`, `{"target_limit_override":10001}`, `{"domain_limit_override":"5"}`, `{"role":"admin"}`} {
		v.want(400, "invalid_input", "admin", "PATCH", path, body)
	}
	v.want(409, "cannot_disable_self", "admin", "PATCH", "/api/v1/admin/users/a1", `{"disabled":true}`)
	v.want(200, "", "admin", "PATCH", "/api/v1/admin/users/a1", `{"disabled":false,"domain_limit_override":5}`)
	v.want(404, "not_found", "admin", "PATCH", "/api/v1/admin/users/missing", `{}`)
}

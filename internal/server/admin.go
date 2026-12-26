package server

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/crypto"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/email"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/telegram"
)

// Bounds of the general settings and per-user overrides, as the UI enforces them.
var general = map[string]int{"default_domain_limit": 10000, "default_target_limit": 1000, "check_interval_hours": 168, "fail_retry_hours": 24}

const maxOverride = 10000

func (a *api) adminRoutes(mux *http.ServeMux) {
	a.adminRoute(mux, "GET /api/v1/admin/health", a.health)
	a.adminRoute(mux, "POST /api/v1/admin/notifications/retry-failed", a.retryFailed)
	a.adminRoute(mux, "GET /api/v1/admin/settings/telegram", a.botSettings)
	a.adminRoute(mux, "PUT /api/v1/admin/settings/telegram", a.updateBot)
	a.adminRoute(mux, "POST /api/v1/admin/settings/telegram/test", a.testBot)
	a.adminRoute(mux, "GET /api/v1/admin/settings/smtp", a.smtpSettings)
	a.adminRoute(mux, "PUT /api/v1/admin/settings/smtp", a.updateSMTP)
	a.adminRoute(mux, "POST /api/v1/admin/settings/smtp/test", a.testSMTP)
	a.adminRoute(mux, "GET /api/v1/admin/settings/general", a.generalSettings)
	a.adminRoute(mux, "PUT /api/v1/admin/settings/general", a.updateGeneral)
	a.adminRoute(mux, "GET /api/v1/admin/users", a.users)
	a.adminRoute(mux, "PATCH /api/v1/admin/users/{kratosId}", a.updateUser)
}

// heartbeat returns the stored time and its age, or nils before the first beat.
func (a *api) heartbeat(key string) (at, age any) {
	v, e := strconv.ParseInt(a.Store.Meta(key), 10, 64)
	if e != nil {
		return nil, nil
	}
	return v, max(0, a.Store.Age(key))
}

func (a *api) health(w http.ResponseWriter, r *http.Request, _ *caller) {
	v, e := db.One(a.Store, `SELECT (SELECT count(*) FROM users) total_users,
 (SELECT count(*) FROM users WHERE disabled_at IS NULL) active_users,
 (SELECT count(*) FROM domains) total_domains,
 (SELECT count(*) FROM ssl_targets) total_ssl_targets,
 (SELECT count(*) FROM notifications WHERE status='pending') notifications_pending,
 (SELECT count(*) FROM notifications WHERE status='sent') notifications_sent,
 (SELECT count(*) FROM notifications WHERE status='failed') notifications_failed`)
	if e != nil {
		storeError(w, r, e)
		return
	}
	_, v["worker_heartbeat_age_secs"] = a.heartbeat("worker_heartbeat")
	_, v["bot_heartbeat_age_secs"] = a.heartbeat("bot_heartbeat")
	v["bot_status"] = a.Bot.Status()
	v["health_max_age_secs"] = a.Config.MaxAge
	reply(w, 200, v)
}

func (a *api) retryFailed(w http.ResponseWriter, r *http.Request, _ *caller) {
	res, e := a.Store.Exec(`UPDATE notifications SET status='pending',last_error='',next_attempt_at=unixepoch()
 WHERE status='failed' AND attempts<10 AND expires_at+604800>unixepoch()
 AND NOT (channel='telegram' AND user_id IN (SELECT user_id FROM user_notification_settings WHERE telegram_blocked=1))`)
	if e != nil {
		storeError(w, r, e)
		return
	}
	n, e := res.RowsAffected()
	if e != nil {
		storeError(w, r, e)
		return
	}
	reply(w, 200, map[string]any{"retried": n})
}

func (a *api) botSettings(w http.ResponseWriter, r *http.Request, _ *caller) {
	s, e := db.SettingsOf(a.Store)
	if e != nil {
		storeError(w, r, e)
		return
	}
	masked := ""
	if enc := s["telegram_bot_token_enc"]; enc != "" {
		masked = "***"
		if token, e := crypto.Open(a.Config.Key, enc); e == nil {
			masked = crypto.Mask(token)
		}
	}
	at, _ := a.heartbeat("bot_heartbeat")
	reply(w, 200, map[string]any{
		"enabled":        s["telegram_enabled"] == "true",
		"has_token":      s["telegram_bot_token_enc"] != "",
		"token_masked":   masked,
		"bot_username":   strings.TrimPrefix(s["telegram_bot_username"], "@"),
		"bot_id":         s["telegram_bot_id"],
		"status":         a.Bot.Status(),
		"last_error":     a.Store.Meta("bot_last_error"),
		"last_heartbeat": at,
	})
}

func invalidToken(w http.ResponseWriter) {
	fail(w, 400, "invalid_token", "The bot token is malformed or Telegram rejected it")
}

func (a *api) updateBot(w http.ResponseWriter, r *http.Request, c *caller) {
	var in struct {
		Enabled *bool  `json:"enabled"`
		Token   string `json:"bot_token"`
		Clear   bool   `json:"clear_token"`
	}
	if !decode(w, r, &in) {
		return
	}
	token := strings.TrimSpace(in.Token)
	if in.Enabled == nil || in.Clear && (*in.Enabled || token != "") {
		invalid(w, "Invalid bot settings")
		return
	}
	if token != "" && !telegram.ValidToken(token) {
		invalidToken(w)
		return
	}
	s, e := db.SettingsOf(a.Store)
	if e != nil {
		storeError(w, r, e)
		return
	}
	if *in.Enabled && token == "" && s["telegram_bot_token_enc"] == "" {
		invalid(w, "A bot token is required to enable the bot")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), seconds(10))
	defer cancel()
	if e = a.Bot.Configure(ctx, *in.Enabled, token, in.Clear); e != nil {
		switch {
		case telegram.Refused(e):
			invalidToken(w)
		case e.Error() == "telegram_unavailable" || telegram.Retry(e) > 0:
			telegramFailure(w, e)
		default:
			storeError(w, r, e)
		}
		return
	}
	a.botSettings(w, r, c)
}

func (a *api) testBot(w http.ResponseWriter, r *http.Request, _ *caller) {
	s, e := db.SettingsOf(a.Store)
	if e != nil {
		storeError(w, r, e)
		return
	}
	token, e := crypto.Open(a.Config.Key, s["telegram_bot_token_enc"])
	if e != nil {
		botMissing(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), seconds(10))
	defer cancel()
	bot, e := a.Bot.GetMe(ctx, token)
	if e != nil {
		telegramFailure(w, e)
		return
	}
	reply(w, 200, map[string]any{"status": a.Bot.Status(), "bot_username": bot.Username, "bot_id": strconv.FormatInt(bot.ID, 10)})
}

func (a *api) smtpSettings(w http.ResponseWriter, r *http.Request, _ *caller) {
	s, e := db.SettingsOf(a.Store)
	if e != nil {
		storeError(w, r, e)
		return
	}
	port, mode, name := s.Int("smtp_port"), s["smtp_tls_mode"], s["smtp_from_name"]
	if mode == "" {
		mode, name = "smtps", "GeekDomainWatch"
	}
	if port == 0 {
		port = 465
	}
	reply(w, 200, map[string]any{
		"enabled": s["smtp_enabled"] == "true", "host": s["smtp_host"], "port": port, "tls_mode": mode,
		"username": s["smtp_username"], "has_password": s["smtp_password_enc"] != "",
		"from_address": s["smtp_from_address"], "from_name": name,
	})
}

func (a *api) updateSMTP(w http.ResponseWriter, r *http.Request, c *caller) {
	var in struct {
		Enabled  *bool  `json:"enabled"`
		Host     string `json:"host"`
		Port     int    `json:"port"`
		Mode     string `json:"tls_mode"`
		Username string `json:"username"`
		Password string `json:"password"`
		From     string `json:"from_address"`
		Name     string `json:"from_name"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Enabled == nil {
		invalid(w, "Invalid SMTP settings")
		return
	}
	e := a.Mail.Configure(email.Config{Enabled: *in.Enabled, Host: strings.TrimSpace(in.Host), Port: in.Port, Mode: in.Mode, Username: strings.TrimSpace(in.Username), From: strings.TrimSpace(in.From), Name: strings.TrimSpace(in.Name)}, in.Password)
	if e != nil {
		if strings.HasPrefix(e.Error(), "smtp_") {
			invalid(w, "Invalid SMTP host, port, TLS mode or sender address")
		} else {
			storeError(w, r, e)
		}
		return
	}
	a.smtpSettings(w, r, c)
}

func (a *api) testSMTP(w http.ResponseWriter, r *http.Request, _ *caller) {
	var in struct {
		To string `json:"to"`
	}
	if !decode(w, r, &in) {
		return
	}
	to := strings.TrimSpace(in.To)
	if !email.Valid(to) {
		invalid(w, "Invalid email address")
		return
	}
	if !a.smtpReady(w, r) {
		return
	}
	if e := a.Mail.Test(r.Context(), to); e != nil {
		smtpFailure(w, e)
		return
	}
	noContent(w)
}

func (a *api) generalSettings(w http.ResponseWriter, r *http.Request, _ *caller) {
	s, e := db.SettingsOf(a.Store)
	if e != nil {
		storeError(w, r, e)
		return
	}
	out := map[string]int{}
	for key := range general {
		out[key] = s.Int(key)
	}
	reply(w, 200, out)
}

func (a *api) updateGeneral(w http.ResponseWriter, r *http.Request, c *caller) {
	var in map[string]*int
	if !decode(w, r, &in) {
		return
	}
	values := db.Settings{}
	for key, upper := range general {
		if v := in[key]; v != nil && *v >= 1 && *v <= upper {
			values[key] = strconv.Itoa(*v)
		}
	}
	if len(values) != len(general) || len(in) != len(general) {
		invalid(w, "Invalid limits")
		return
	}
	if e := a.Store.Save(values); e != nil {
		storeError(w, r, e)
		return
	}
	a.generalSettings(w, r, c)
}

const userSelect = `SELECT u.kratos_id,u.kratos_email,u.display_name,
 (SELECT count(*) FROM domains WHERE user_id=u.kratos_id) domain_count,
 (SELECT count(*) FROM ssl_targets t JOIN domains d ON d.id=t.domain_id WHERE d.user_id=u.kratos_id) ssl_target_count,
 n.telegram_chat_id IS NOT NULL telegram_linked,n.telegram_enabled,n.email_enabled,
 u.domain_limit_override,u.target_limit_override,u.disabled_at,u.created_at,u.last_seen_at
 FROM users u JOIN user_notification_settings n ON n.user_id=u.kratos_id`

func (a *api) users(w http.ResponseWriter, r *http.Request, _ *caller) {
	items, e := db.Rows(a.Store, userSelect+" ORDER BY u.created_at,u.kratos_id")
	if e != nil {
		storeError(w, r, e)
		return
	}
	reply(w, 200, map[string]any{"items": items})
}

func (a *api) updateUser(w http.ResponseWriter, r *http.Request, c *caller) {
	var in struct {
		Disabled opt[bool] `json:"disabled"`
		Domains  opt[int]  `json:"domain_limit_override"`
		Targets  opt[int]  `json:"target_limit_override"`
	}
	if !decode(w, r, &in) {
		return
	}
	id := r.PathValue("kratosId")
	if in.Disabled.Null {
		invalid(w, "Invalid account state")
		return
	}
	for _, v := range []opt[int]{in.Domains, in.Targets} {
		if v.Set && !v.Null && (v.V < 1 || v.V > maxOverride) {
			invalid(w, "Limits must be between 1 and 10000")
			return
		}
	}
	if in.Disabled.V && id == c.id {
		fail(w, 409, "cannot_disable_self", "You cannot suspend your own account")
		return
	}
	var user db.Row
	e := a.Store.Tx(func(tx *sql.Tx) error {
		if _, e := db.One(tx, "SELECT 1 x FROM users WHERE kratos_id=?", id); e != nil {
			return e
		}
		var statements []string
		var args []any
		if in.Disabled.Set {
			statements = append(statements, "disabled_at=CASE WHEN ? THEN coalesce(disabled_at,unixepoch()) END")
			args = append(args, in.Disabled.V)
		}
		for column, v := range map[string]opt[int]{"domain_limit_override": in.Domains, "target_limit_override": in.Targets} {
			if !v.Set {
				continue
			}
			var value any
			if !v.Null {
				value = v.V
			}
			statements = append(statements, column+"=?")
			args = append(args, value)
		}
		if len(statements) > 0 {
			if _, e := tx.Exec("UPDATE users SET "+strings.Join(statements, ",")+" WHERE kratos_id=?", append(args, id)...); e != nil {
				return e
			}
		}
		var e error
		user, e = db.One(tx, userSelect+" WHERE u.kratos_id=?", id)
		return e
	})
	if errors.Is(e, sql.ErrNoRows) {
		notFound(w)
		return
	}
	if e != nil {
		storeError(w, r, e)
		return
	}
	reply(w, 200, user)
}

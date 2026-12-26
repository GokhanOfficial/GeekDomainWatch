package server

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/domain"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/email"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/telegram"
)

var validCode = regexp.MustCompile(`^[0-9]{6}$`).MatchString

func (a *api) settingsRoutes(mux *http.ServeMux) {
	a.route(mux, "GET /api/v1/settings/notifications", a.notificationSettings)
	a.route(mux, "PATCH /api/v1/settings/notifications", a.updateNotificationSettings)
	a.route(mux, "POST /api/v1/settings/telegram/link", a.linkTelegram)
	a.route(mux, "DELETE /api/v1/settings/telegram", a.unlinkTelegram)
	a.route(mux, "POST /api/v1/settings/telegram/test", a.testTelegram)
	a.route(mux, "POST /api/v1/settings/email/verify-request", a.requestEmailCode)
	a.route(mux, "POST /api/v1/settings/email/verify-confirm", a.confirmEmailCode)
	a.route(mux, "POST /api/v1/settings/email/test", a.testEmail)
	a.route(mux, "GET /api/v1/notifications", a.listNotifications)
}

func (a *api) writeNotificationSettings(w http.ResponseWriter, r *http.Request, c *caller) {
	p, e := db.Profile(a.Store, c.id)
	if e != nil {
		storeError(w, r, e)
		return
	}
	s, e := db.SettingsOf(a.Store)
	if e != nil {
		storeError(w, r, e)
		return
	}
	reply(w, 200, map[string]any{
		"telegram_enabled":        p.Bool("telegram_enabled"),
		"telegram_linked":         p.Bool("telegram_linked"),
		"telegram_username":       p.String("telegram_username"),
		"telegram_linked_at":      p["telegram_linked_at"],
		"telegram_blocked":        p.Bool("telegram_blocked"),
		"telegram_bot_configured": telegram.Configured(s),
		"telegram_bot_username":   strings.TrimPrefix(s["telegram_bot_username"], "@"),
		"email_enabled":           p.Bool("email_enabled"),
		"email_mode":              p.String("email_mode"),
		"kratos_email":            p.String("kratos_email"),
		"kratos_email_verified":   p.Bool("kratos_email_verified"),
		"custom_email":            p.String("custom_email"),
		"custom_email_verified":   p.Bool("custom_email_verified"),
		"smtp_configured":         email.Configured(s),
		"default_domain_days":     p.Days("default_domain_days"),
		"default_ssl_days":        p.Days("default_ssl_days"),
	})
}

func (a *api) notificationSettings(w http.ResponseWriter, r *http.Request, c *caller) {
	a.writeNotificationSettings(w, r, c)
}

func (a *api) updateNotificationSettings(w http.ResponseWriter, r *http.Request, c *caller) {
	var in struct {
		Telegram   opt[bool]   `json:"telegram_enabled"`
		Email      opt[bool]   `json:"email_enabled"`
		Mode       opt[string] `json:"email_mode"`
		DomainDays opt[[]int]  `json:"default_domain_days"`
		SSLDays    opt[[]int]  `json:"default_ssl_days"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Telegram.Null || in.Email.Null || in.Mode.Null || in.DomainDays.Null || in.SSLDays.Null {
		invalid(w, "Settings cannot be null")
		return
	}
	p := c.profile
	next := db.Row{}
	for k, v := range p {
		next[k] = v
	}
	if in.Telegram.Set {
		next["telegram_enabled"] = in.Telegram.V
	}
	if in.Email.Set {
		next["email_enabled"] = in.Email.V
	}
	if in.Mode.Set {
		if in.Mode.V != "kratos" && in.Mode.V != "custom" {
			invalid(w, "Unknown email mode")
			return
		}
		next["email_mode"] = in.Mode.V
	}
	days := map[string]opt[[]int]{"domain": in.DomainDays, "ssl": in.SSLDays}
	for _, v := range days {
		if v.Set {
			if _, e := domain.Days(v.V); e != nil {
				invalid(w, "Use 1 to 12 different days between 1 and 365")
				return
			}
		}
	}
	if in.Telegram.Set && in.Telegram.V && !p.Bool("telegram_linked") {
		fail(w, 409, "telegram_not_linked", "Link a Telegram chat first")
		return
	}
	// Only a change to the channel is checked, so other settings stay editable
	// when the account address loses its verification.
	custom := in.Mode.Set && in.Mode.V == "custom" && !p.Bool("custom_email_verified")
	if custom || (in.Email.Set || in.Mode.Set) && next.Bool("email_enabled") && next.Email() == "" {
		fail(w, 409, "email_not_verified", "Verify an email address first")
		return
	}
	if _, e := a.Store.Exec("UPDATE user_notification_settings SET telegram_enabled=?,email_enabled=?,email_mode=?,updated_at=unixepoch() WHERE user_id=?",
		next.Bool("telegram_enabled"), next.Bool("email_enabled"), next.String("email_mode"), c.id); e != nil {
		storeError(w, r, e)
		return
	}
	for kind, v := range days {
		if !v.Set {
			continue
		}
		if e := a.Store.SetDays(c.id, 0, kind, slices.Clone(v.V)); e != nil {
			storeError(w, r, e)
			return
		}
	}
	a.writeNotificationSettings(w, r, c)
}

func botMissing(w http.ResponseWriter) {
	fail(w, 503, "telegram_not_configured", "The Telegram bot is not configured")
}

func smtpMissing(w http.ResponseWriter) {
	fail(w, 503, "smtp_not_configured", "Email delivery is not configured")
}

// botReady reports the settings when the bot can be used.
func (a *api) botReady(w http.ResponseWriter, r *http.Request) bool {
	s, e := db.SettingsOf(a.Store)
	if e != nil {
		storeError(w, r, e)
		return false
	}
	if !telegram.Configured(s) {
		botMissing(w)
		return false
	}
	return true
}

func (a *api) smtpReady(w http.ResponseWriter, r *http.Request) bool {
	s, e := db.SettingsOf(a.Store)
	if e != nil {
		storeError(w, r, e)
		return false
	}
	if !email.Configured(s) {
		smtpMissing(w)
		return false
	}
	return true
}

func (a *api) linkTelegram(w http.ResponseWriter, r *http.Request, c *caller) {
	if !a.botReady(w, r) || a.limited(w, r, c, "telegram-link", 5, 60) {
		return
	}
	link, e := a.Bot.Link(c.id)
	if e != nil {
		storeError(w, r, e)
		return
	}
	reply(w, 200, map[string]any{"deep_link": link.DeepLink, "command": link.Command, "bot_username": link.Username, "expires_at": link.Expires})
}

func (a *api) unlinkTelegram(w http.ResponseWriter, r *http.Request, c *caller) {
	e := a.Store.Tx(func(tx *sql.Tx) error {
		if _, e := tx.Exec("UPDATE user_notification_settings SET telegram_chat_id=NULL,telegram_username='',telegram_linked_at=NULL,telegram_enabled=0,telegram_blocked=0,updated_at=unixepoch() WHERE user_id=?", c.id); e != nil {
			return e
		}
		// A pairing link that is still open must not bind the chat again.
		_, e := tx.Exec("DELETE FROM verification_tokens WHERE user_id=? AND purpose='telegram_link'", c.id)
		return e
	})
	if e != nil {
		storeError(w, r, e)
		return
	}
	noContent(w)
}

// telegramFailure is shown to the user, so it never carries upstream text.
func telegramFailure(w http.ResponseWriter, e error) {
	message := "Telegram could not be reached"
	switch {
	case telegram.Blocked(e):
		message = "Telegram refused delivery: the bot is blocked in this chat"
	case telegram.Retry(e) > 0:
		message = "Telegram rate limit reached, try again later"
	case telegram.Refused(e):
		message = "Telegram rejected the bot token"
	}
	fail(w, 502, "telegram_failed", message)
}

func (a *api) testTelegram(w http.ResponseWriter, r *http.Request, c *caller) {
	if !c.profile.Bool("telegram_linked") {
		fail(w, 409, "telegram_not_linked", "Link a Telegram chat first")
		return
	}
	if !a.botReady(w, r) {
		return
	}
	if !a.Bot.Ready() {
		botMissing(w)
		return
	}
	if a.limited(w, r, c, "telegram-test", 1, 60) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), seconds(10))
	defer cancel()
	if e := a.Bot.Send(ctx, c.profile.Int("telegram_chat_id"), "GeekDomainWatch test"); e != nil {
		telegramFailure(w, e)
		return
	}
	noContent(w)
}

// smtpFailure keeps only the fixed stage codes of the mail package.
func smtpFailure(w http.ResponseWriter, e error) {
	message := "Email delivery failed"
	if strings.HasPrefix(e.Error(), "smtp_") {
		message += " (" + e.Error() + ")"
	}
	fail(w, 502, "smtp_failed", message)
}

func (a *api) requestEmailCode(w http.ResponseWriter, r *http.Request, c *caller) {
	var in struct {
		Email string `json:"email"`
	}
	if !decode(w, r, &in) || !a.smtpReady(w, r) {
		return
	}
	to := strings.TrimSpace(in.Email)
	if !email.Valid(to) {
		invalid(w, "Invalid email address")
		return
	}
	if a.limited(w, r, c, "email-code", 3, 600) {
		return
	}
	// Also bound the mail one address can receive, whoever asks.
	if wait := a.limits.Wait("email-to:"+strings.ToLower(to), 3, seconds(600)); wait > 0 {
		rateLimited(w, wait)
		return
	}
	expires, e := a.Mail.Verify(r.Context(), c.id, to)
	if e != nil {
		if strings.HasPrefix(e.Error(), "smtp_") {
			smtpFailure(w, e)
		} else {
			storeError(w, r, e)
		}
		return
	}
	reply(w, 202, map[string]any{"expires_at": expires})
}

func (a *api) confirmEmailCode(w http.ResponseWriter, r *http.Request, c *caller) {
	var in struct {
		Code string `json:"code"`
	}
	// The attempt budget is what protects a six digit code from guessing.
	if !decode(w, r, &in) || a.limited(w, r, c, "email-confirm", 5, 600) {
		return
	}
	code := strings.TrimSpace(in.Code)
	e := sql.ErrNoRows
	if validCode(code) {
		e = a.Store.Confirm(c.id, code)
	}
	if errors.Is(e, sql.ErrNoRows) {
		fail(w, 400, "invalid_code", "The code is wrong or has expired")
		return
	}
	if e != nil {
		storeError(w, r, e)
		return
	}
	noContent(w)
}

func (a *api) testEmail(w http.ResponseWriter, r *http.Request, c *caller) {
	if !a.smtpReady(w, r) {
		return
	}
	to := c.profile.Email()
	if to == "" {
		fail(w, 409, "email_not_verified", "Verify an email address first")
		return
	}
	if a.limited(w, r, c, "email-test", 1, 60) {
		return
	}
	if e := a.Mail.Test(r.Context(), to); e != nil {
		smtpFailure(w, e)
		return
	}
	noContent(w)
}

func (a *api) listNotifications(w http.ResponseWriter, r *http.Request, c *caller) {
	page, size, ok := paging(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	channel, status := q.Get("channel"), q.Get("status")
	var id int64
	var e error
	if v := q.Get("domain_id"); v != "" {
		if id, e = strconv.ParseInt(v, 10, 64); e != nil || id <= 0 {
			invalid(w, "Invalid domain")
			return
		}
	}
	if !slices.Contains([]string{"", "telegram", "email"}, channel) || !slices.Contains([]string{"", "pending", "sent", "skipped", "failed"}, status) {
		invalid(w, "Invalid channel or status")
		return
	}
	const where = " WHERE n.user_id=? AND (?='' OR n.channel=?) AND (?='' OR n.status=?) AND (?=0 OR n.domain_id=?)"
	args := []any{c.id, channel, channel, status, status, id, id}
	var total int
	if e = a.Store.QueryRow("SELECT count(*) FROM notifications n"+where, args...).Scan(&total); e != nil {
		storeError(w, r, e)
		return
	}
	items, e := db.Rows(a.Store, notificationSelect+where+" ORDER BY n.created_at DESC,n.id DESC LIMIT ? OFFSET ?", append(args, size, (page-1)*size)...)
	if e != nil {
		storeError(w, r, e)
		return
	}
	reply(w, 200, map[string]any{"items": items, "page": page, "page_size": size, "total": total})
}

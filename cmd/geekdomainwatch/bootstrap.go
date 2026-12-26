package main

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/config"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/crypto"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/email"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/telegram"
)

// seed copies the BOOTSTRAP_* values into empty admin settings. It never
// overwrites, never stops the service and never logs a value.
func seed(ctx context.Context, c config.Config, s *db.Store, bot *telegram.BotManager, mailer email.EmailSender) {
	current, e := db.SettingsOf(s)
	if e != nil {
		slog.Warn("bootstrap skipped: settings unavailable")
		return
	}
	b := c.Bootstrap
	if b.TelegramToken != "" && current["telegram_bot_token_enc"] == "" {
		seedBot(ctx, c, s, bot)
	}
	if b.SMTPHost != "" && current["smtp_host"] == "" {
		seedSMTP(b, mailer)
	}
}

func seedBot(ctx context.Context, c config.Config, s *db.Store, bot *telegram.BotManager) {
	token := c.Bootstrap.TelegramToken
	if !telegram.ValidToken(token) {
		slog.Warn("bootstrap: BOOTSTRAP_TELEGRAM_BOT_TOKEN is malformed, ignored")
		return
	}
	enc, e := crypto.Seal(c.Key, token)
	if e == nil {
		e = s.Save(db.Settings{"telegram_enabled": "true", "telegram_bot_token_enc": enc, "telegram_bot_id": "", "telegram_bot_username": ""})
	}
	if e == nil {
		e = s.SetMeta("bot_last_update_id", "0")
	}
	if e != nil {
		slog.Warn("bootstrap: the Telegram token could not be stored")
		return
	}
	attempt, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	me, e := bot.GetMe(attempt, token)
	if e != nil {
		// The running bot keeps retrying until it learns its name.
		slog.Warn("bootstrap: Telegram getMe failed", "reason", e.Error())
		return
	}
	if s.Save(db.Settings{"telegram_bot_id": strconv.FormatInt(me.ID, 10), "telegram_bot_username": me.Username}) != nil {
		slog.Warn("bootstrap: the bot name could not be stored")
	}
}

func seedSMTP(b config.Bootstrap, mailer email.EmailSender) {
	port := 0 // the mode's usual port
	if b.SMTPPort != "" {
		var e error
		if port, e = strconv.Atoi(b.SMTPPort); e != nil || port < 1 || port > 65535 {
			slog.Warn("bootstrap: BOOTSTRAP_SMTP_PORT is invalid, SMTP not seeded")
			return
		}
	}
	mode := strings.ToLower(strings.TrimSpace(b.SMTPMode))
	if mode == "" {
		mode = "smtps"
		if port == 587 {
			mode = "starttls"
		}
	}
	cfg := email.Config{Enabled: true, Host: b.SMTPHost, Port: port, Mode: mode, Username: b.SMTPUser, From: b.SMTPFromAddress, Name: b.SMTPFromName}
	if mailer.Configure(cfg, b.SMTPPassword) != nil {
		slog.Warn("bootstrap: SMTP settings are incomplete or invalid, not seeded")
		return
	}
	if b.SMTPUser != "" && b.SMTPPassword == "" {
		slog.Warn("bootstrap: SMTP username set without a password; delivery stays unconfigured")
	}
}

package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/config"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/crypto"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/email"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/telegram"
)

func TestBootstrapSeed(t *testing.T) {
	var down atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case down.Load():
			w.WriteHeader(500)
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			io.WriteString(w, `{"ok":true,"result":{"id":123456,"username":"example_watch_bot"}}`)
		default:
			io.WriteString(w, `{"ok":true,"result":[]}`)
		}
	}))
	defer srv.Close()
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	defer slog.SetDefault(previous)

	token := "123456:" + strings.Repeat("s", 30)
	const password = " pass with spaces "
	t.Setenv("APP_ENCRYPTION_KEY", strings.Repeat("11", 32))
	for name, value := range map[string]string{
		"BOOTSTRAP_TELEGRAM_BOT_TOKEN": token, "BOOTSTRAP_SMTP_HOST": "mail.example.com", "BOOTSTRAP_SMTP_PORT": "587",
		"BOOTSTRAP_SMTP_USERNAME": "alerts@example.com", "BOOTSTRAP_SMTP_PASSWORD": password, "BOOTSTRAP_SMTP_FROM_ADDRESS": "alerts@example.com",
	} {
		t.Setenv(name, value)
	}
	c, e := config.Load(true)
	if e != nil {
		t.Fatal(e)
	}

	open := func() (*db.Store, *telegram.BotManager, context.Context) {
		s, e := db.Open(filepath.Join(t.TempDir(), "x"))
		if e != nil {
			t.Fatal(e)
		}
		ctx, cancel := context.WithCancel(context.Background())
		bot := telegram.New(ctx, s, c.Key, srv.URL, "https://example.com")
		t.Cleanup(func() { cancel(); bot.Stop(); s.Close() })
		return s, bot, ctx
	}
	settings := func(s *db.Store) db.Settings {
		v, e := db.SettingsOf(s)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}

	s, bot, ctx := open()
	mailer := email.EmailSender{Store: s, Key: c.Key}
	seed(ctx, c, s, bot, mailer)
	v := settings(s)
	if opened, e := crypto.Open(c.Key, v["telegram_bot_token_enc"]); e != nil || opened != token {
		t.Fatal("token", e)
	}
	if v["telegram_enabled"] != "true" || v["telegram_bot_id"] != "123456" || v["telegram_bot_username"] != "example_watch_bot" || !telegram.Configured(v) {
		t.Fatal("bot settings")
	}
	if opened, e := crypto.Open(c.Key, v["smtp_password_enc"]); e != nil || opened != password {
		t.Fatal("password", e)
	}
	if !email.Configured(v) || v["smtp_port"] != "587" || v["smtp_tls_mode"] != "starttls" || v["smtp_from_name"] != "GeekDomainWatch" {
		t.Fatal("smtp settings", v["smtp_tls_mode"])
	}

	// Stored settings always win.
	other := c
	other.Bootstrap.TelegramToken = "654321:" + strings.Repeat("o", 30)
	other.Bootstrap.SMTPHost = "other.example.org"
	other.Bootstrap.SMTPPassword = "other"
	seed(ctx, other, s, bot, mailer)
	after := settings(s)
	if after["telegram_bot_token_enc"] != v["telegram_bot_token_enc"] || after["smtp_host"] != "mail.example.com" || after["smtp_password_enc"] != v["smtp_password_enc"] {
		t.Fatal("overwritten")
	}

	// Unreachable Telegram: the token is kept and the running bot learns its name later.
	down.Store(true)
	s, bot, ctx = open()
	seed(ctx, c, s, bot, email.EmailSender{Store: s, Key: c.Key})
	v = settings(s)
	if v["telegram_bot_token_enc"] == "" || v["telegram_bot_username"] != "" {
		t.Fatal("offline seed")
	}
	down.Store(false)
	if e = bot.Reload(); e != nil {
		t.Fatal(e)
	}
	for end := time.Now().Add(8 * time.Second); settings(s)["telegram_bot_username"] == ""; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("bot name never filled")
		}
	}

	// Invalid values are skipped without failing startup.
	s, bot, ctx = open()
	broken := c
	broken.Bootstrap.TelegramToken = "not-a-token-secret"
	broken.Bootstrap.SMTPFromAddress = "broken"
	seed(ctx, broken, s, bot, email.EmailSender{Store: s, Key: c.Key})
	broken.Bootstrap.SMTPPort = "abc"
	seed(ctx, broken, s, bot, email.EmailSender{Store: s, Key: c.Key})
	v = settings(s)
	if v["telegram_bot_token_enc"] != "" || v["smtp_host"] != "" {
		t.Fatal("invalid seed stored")
	}

	out := logs.String()
	if !strings.Contains(out, "bootstrap") || strings.Contains(out, token) || strings.Contains(out, "pass with spaces") || strings.Contains(out, "not-a-token-secret") {
		t.Fatal(out)
	}
}

package email

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/crypto"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
)

type Config struct {
	Enabled                    bool
	Host                       string
	Port                       int
	Mode, Username, From, Name string
}

// Configured reports that SMTP is enabled and complete enough to deliver.
func Configured(s db.Settings) bool {
	return s["smtp_enabled"] == "true" && s["smtp_host"] != "" && s["smtp_port"] != "" && s["smtp_tls_mode"] != "" &&
		s["smtp_from_address"] != "" && (s["smtp_username"] == "" || s["smtp_password_enc"] != "")
}

type EmailSender struct {
	Store *db.Store
	Key   []byte
}

func (s EmailSender) Configure(c Config, password string) error {
	// A disabled configuration may be incomplete; what is filled in must still be valid.
	if c.Enabled && (c.Host == "" || c.From == "") || c.From != "" && !Valid(c.From) || strings.ContainsAny(c.Host+c.Name+c.Username, "\r\n") || c.Mode != "smtps" && c.Mode != "starttls" && c.Mode != "none" {
		return errors.New("smtp_configuration")
	}
	if c.Port == 0 {
		c.Port = map[string]int{"smtps": 465, "starttls": 587, "none": 25}[c.Mode]
	}
	if c.Port < 1 || c.Port > 65535 {
		return errors.New("smtp_port")
	}
	v := db.Settings{"smtp_enabled": strconv.FormatBool(c.Enabled), "smtp_host": c.Host, "smtp_port": strconv.Itoa(c.Port), "smtp_tls_mode": c.Mode, "smtp_username": c.Username, "smtp_from_address": c.From, "smtp_from_name": c.Name}
	if password != "" {
		enc, e := crypto.Seal(s.Key, password)
		if e != nil {
			return e
		}
		v["smtp_password_enc"] = enc
	}
	return s.Store.Save(v)
}

func (s EmailSender) Send(ctx context.Context, to, subject, text, html string) error {
	cfg, e := db.SettingsOf(s.Store)
	if e != nil {
		return e
	}
	return Send(ctx, cfg, s.Key, to, subject, text, html)
}

func (s EmailSender) Test(ctx context.Context, to string) error {
	return s.Send(ctx, to, "GeekDomainWatch", "GeekDomainWatch test", "<p>GeekDomainWatch test</p>")
}

func (s EmailSender) TestUser(ctx context.Context, uid string) error {
	p, e := db.Profile(s.Store, uid)
	if e != nil {
		return e
	}
	return s.Test(ctx, p.Email())
}

func (s EmailSender) Verify(ctx context.Context, uid, to string) (int64, error) {
	n, e := rand.Int(rand.Reader, big.NewInt(1000000))
	if e != nil {
		return 0, e
	}
	code := fmt.Sprintf("%06d", n)
	body := "Doğrulama kodu / Verification code: " + code
	if e = s.Send(ctx, to, "GeekDomainWatch", body, "<p>"+body+"</p>"); e != nil {
		return 0, e
	}
	until := time.Now().Unix() + 900
	return until, s.Store.Issue(uid, "email_verify", code, to, until)
}

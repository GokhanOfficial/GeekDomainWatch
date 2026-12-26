package config

import (
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	Addr, Public, Path, KratosPublic, Kratos, Login, Settings, Role, Telegram string
	Emails                                                                    []string
	Proxies                                                                   []netip.Prefix
	Workers, MaxAge                                                           int
	Key, CSRF                                                                 []byte
	Level                                                                     slog.Level
	Bootstrap                                                                 Bootstrap
}

// Bootstrap seeds admin settings on first start. Stored settings always win.
type Bootstrap struct {
	TelegramToken                               string
	SMTPHost, SMTPPort, SMTPMode, SMTPUser      string
	SMTPPassword, SMTPFromAddress, SMTPFromName string
}

func env(name, def string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return def
}

func Load(serve bool) (Config, error) {
	c := Config{
		Addr:         env("HTTP_ADDR", ":8080"),
		Path:         env("DB_PATH", filepath.Join(env("DATA_DIR", "/data"), "geekdomainwatch.db")),
		Public:       env("APP_PUBLIC_URL", "http://localhost:8080"),
		KratosPublic: env("KRATOS_PUBLIC_URL", "https://id.example.com"),
		Kratos:       env("KRATOS_INTERNAL_URL", "http://ory-kratos:4433"),
		Login:        env("AUTH_LOGIN_URL", "https://auth.example.com/login"),
		Settings:     env("AUTH_SETTINGS_URL", "https://auth.example.com/settings"),
		Role:         env("ADMIN_ROLE_NAME", "admin"),
		Telegram:     env("TELEGRAM_API_BASE", "https://api.telegram.org"),
	}
	c.Workers, _ = strconv.Atoi(env("WORKER_CONCURRENCY", "4"))
	c.MaxAge, _ = strconv.Atoi(env("HEALTH_MAX_AGE_SECS", "300"))
	if _, _, e := net.SplitHostPort(c.Addr); e != nil || c.Workers < 1 || c.Workers > 32 || c.MaxAge < 60 || c.Level.UnmarshalText([]byte(env("LOG_LEVEL", "info"))) != nil {
		return c, errors.New("invalid server configuration")
	}
	for _, p := range []*string{&c.Public, &c.KratosPublic, &c.Kratos, &c.Login, &c.Settings, &c.Telegram} {
		*p = strings.TrimRight(*p, "/")
		u, e := url.Parse(*p)
		if e != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Fragment != "" || (p == &c.Public && (u.Path != "" || u.RawQuery != "")) {
			return c, errors.New("invalid service URL")
		}
	}
	for _, s := range strings.Split(os.Getenv("ADMIN_EMAILS"), ",") {
		if s = strings.TrimSpace(s); s != "" {
			c.Emails = append(c.Emails, s)
		}
	}
	proxies, ok := os.LookupEnv("TRUSTED_PROXY_CIDRS")
	if !ok {
		proxies = "127.0.0.1/32,::1/128,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16"
	}
	if proxies != "" {
		for _, s := range strings.Split(proxies, ",") {
			p, e := netip.ParsePrefix(strings.TrimSpace(s))
			if e != nil {
				return c, errors.New("invalid proxy CIDR")
			}
			c.Proxies = append(c.Proxies, p)
		}
	}
	if serve {
		raw := env("APP_ENCRYPTION_KEY", "")
		var e error
		if len(raw) == 64 {
			c.Key, e = hex.DecodeString(raw)
		} else {
			c.Key, e = base64.StdEncoding.DecodeString(raw)
		}
		if e != nil || len(c.Key) != 32 {
			return c, errors.New("APP_ENCRYPTION_KEY requires 32 bytes (base64 or hex)")
		}
		c.CSRF, e = hkdf.Key(sha256.New, c.Key, nil, "GeekDomainWatch CSRF v1", 32)
		if e != nil {
			return c, e
		}
		c.Bootstrap = Bootstrap{
			TelegramToken:   env("BOOTSTRAP_TELEGRAM_BOT_TOKEN", ""),
			SMTPHost:        env("BOOTSTRAP_SMTP_HOST", ""),
			SMTPPort:        env("BOOTSTRAP_SMTP_PORT", ""),
			SMTPMode:        env("BOOTSTRAP_SMTP_TLS_MODE", ""),
			SMTPUser:        env("BOOTSTRAP_SMTP_USERNAME", ""),
			SMTPPassword:    os.Getenv("BOOTSTRAP_SMTP_PASSWORD"),
			SMTPFromAddress: env("BOOTSTRAP_SMTP_FROM_ADDRESS", ""),
			SMTPFromName:    env("BOOTSTRAP_SMTP_FROM_NAME", "GeekDomainWatch"),
		}
	}
	return c, nil
}

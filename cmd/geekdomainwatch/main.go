package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/checker"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/config"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/domain"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/email"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/kratos"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/server"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/telegram"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/worker"
)

var usage = errors.New("usage: geekdomainwatch [serve|healthcheck|backup <dest>|check <host>]")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if e := run(ctx, os.Args[1:]); e != nil {
		slog.Error(e.Error())
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		args = []string{"serve"}
	}
	cmd := args[0]
	if cmd == "check" || cmd == "backup" {
		if len(args) != 2 {
			return usage
		}
	} else if len(args) != 1 || cmd != "serve" && cmd != "healthcheck" {
		return usage
	}
	if cmd == "check" {
		return check(ctx, args[1])
	}
	c, e := config.Load(cmd == "serve")
	if e != nil {
		return e
	}
	if cmd == "healthcheck" {
		return health(ctx, c.Addr)
	}
	if cmd == "backup" {
		if _, e = os.Stat(c.Path); e != nil {
			return errors.New("database unavailable")
		}
	}
	s, e := db.Open(c.Path)
	if e != nil {
		return errors.New("database open failed")
	}
	defer s.Close()
	if cmd == "backup" {
		if e = s.Backup(args[1]); e != nil {
			return errors.New("backup failed")
		}
		return nil
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: c.Level})))
	return serve(ctx, c, s)
}

func check(ctx context.Context, raw string) error {
	d, h, e := domain.ParseInput(raw)
	if e != nil {
		return e
	}
	c := checker.New()
	registration := c.Domain(ctx, d)
	cert := c.SSL(ctx, h, 443)
	if e = json.NewEncoder(os.Stdout).Encode(map[string]any{"domain": d, "host": h, "registration": registration, "ssl": cert}); e != nil {
		return e
	}
	if registration.Code != "" || cert.Code != "" {
		return errors.New("check failed")
	}
	return nil
}

func health(ctx context.Context, addr string) error {
	host, p, e := net.SplitHostPort(addr)
	if e != nil {
		return usage
	}
	if host == "" || host == "0.0.0.0" {
		host = "127.0.0.1"
	} else if host == "::" {
		host = "::1"
	}
	client := &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, e := http.NewRequestWithContext(ctx, "GET", "http://"+net.JoinHostPort(host, p)+"/healthz", nil)
	if e != nil {
		return usage
	}
	res, e := client.Do(r)
	if e != nil {
		return errors.New("healthcheck unavailable")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return errors.New("unhealthy")
	}
	return nil
}

func serve(parent context.Context, c config.Config, s *db.Store) error {
	listener, e := net.Listen("tcp", c.Addr)
	if e != nil {
		return errors.New("listen failed")
	}
	defer listener.Close()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	bot := telegram.New(ctx, s, c.Key, c.Telegram, c.Public)
	defer bot.Stop()
	mailer := email.EmailSender{Store: s, Key: c.Key}
	seed(ctx, c, s, bot, mailer)
	if e = bot.Reload(); e != nil {
		return e
	}
	send := func(ctx context.Context, p db.Row, ch, text, body string) error {
		if ch == "telegram" {
			return bot.Send(ctx, p.Int("telegram_chat_id"), body)
		}
		return mailer.Send(ctx, p.Email(), "GeekDomainWatch", text, "<div>"+strings.ReplaceAll(body, "\n", "<br>")+"</div>")
	}
	pool := worker.New(s, checker.NewWithBackoff(s), c.Workers, send)
	done := make(chan struct{})
	go func() { defer close(done); pool.Run(ctx) }()
	handler := server.New(server.Deps{Store: s, Config: c, Kratos: kratos.New(c.Kratos), Bot: bot, Mail: mailer, Pool: pool})
	srv := http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 40 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32768}
	stopped := make(chan error, 1)
	go func() { stopped <- srv.Serve(listener) }()
	select {
	case <-ctx.Done():
		shutdown, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		e = srv.Shutdown(shutdown)
		if e != nil {
			srv.Close()
		}
	case <-stopped:
		e = errors.New("http server stopped")
		cancel()
	}
	<-done
	return e
}

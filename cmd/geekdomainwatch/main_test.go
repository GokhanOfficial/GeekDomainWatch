package main

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
)

func TestCommands(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DATA_DIR", dir)
	t.Setenv("APP_ENCRYPTION_KEY", "")
	for _, args := range [][]string{{}, {"serve"}, {"backup"}, {"check"}, {"check", "127.0.0.1"}, {"other"}, {"healthcheck"}} {
		if run(context.Background(), args) == nil {
			t.Fatal(args)
		}
	}
	t.Setenv("APP_ENCRYPTION_KEY", strings.Repeat("00", 32))
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	addr := l.Addr().String()
	l.Close()
	t.Setenv("HTTP_ADDR", addr)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- run(ctx, nil) }()
	for until := time.Now().Add(4 * time.Second); time.Now().Before(until); {
		r, e := http.Get("http://" + addr + "/healthz")
		if e == nil {
			r.Body.Close()
			if r.StatusCode == 200 {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if e = run(ctx, []string{"healthcheck"}); e != nil {
		t.Fatal(e)
	}
	dest := filepath.Join(dir, "copy.db")
	if e = run(ctx, []string{"backup", dest}); e != nil {
		t.Fatal(e)
	}
	cancel()
	if e = <-done; e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(dest); e != nil {
		t.Fatal(e)
	}
	s, e := db.Open(dest)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if !s.Healthy(60) {
		t.Fatal("missing heartbeat in backup")
	}
	if e = run(context.Background(), []string{"healthcheck"}); e == nil {
		t.Fatal("stopped process healthy")
	}
}

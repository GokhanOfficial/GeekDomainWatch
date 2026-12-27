package checker

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
)

func TestRegistryRateLimitStopsOtherQueries(t *testing.T) {
	c := New()
	var calls atomic.Int32
	c.dial = func(ctx context.Context, n, addr string) (net.Conn, error) {
		calls.Add(1)
		a, b := net.Pipe()
		go func() {
			defer b.Close()
			bufio.NewReader(b).ReadString('\n')
			fmt.Fprint(b, "Query rate limit exceeded\r\n")
		}()
		return a, nil
	}
	c.servers["com"] = record{host: "registry.example.com", until: time.Now().Add(time.Hour)}
	for _, name := range []string{"example.com", "sub.example.com"} {
		if r := c.whois(context.Background(), name); r.Code != "rate_limited" {
			t.Fatal(r)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("registry contacted after rate limit", calls.Load())
	}
}

func TestDiscoverySingleflight(t *testing.T) {
	c := New()
	var calls atomic.Int32
	c.query = func(ctx context.Context, h, q string) (string, error) {
		calls.Add(1)
		time.Sleep(20 * time.Millisecond)
		return "whois: registry.example.com", nil
	}
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h, e := c.registry(context.Background(), "com")
			if e != nil || h != "registry.example.com" {
				t.Error(h, e)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
}

func TestWhoisPacingHonorsCancellation(t *testing.T) {
	c := New()
	var calls atomic.Int32
	c.dial = func(ctx context.Context, n, addr string) (net.Conn, error) {
		calls.Add(1)
		a, b := net.Pipe()
		go func() { defer b.Close(); bufio.NewReader(b).ReadString('\n'); fmt.Fprint(b, "Expires: 2028-09-13\r\n") }()
		return a, nil
	}
	if _, e := c.lookup(context.Background(), "registry.example.com", "example.com"); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, e := c.lookup(ctx, "registry.example.com", "sub.example.com"); e == nil || calls.Load() != 1 {
		t.Fatal("unpaced calls", calls.Load())
	}
}

func TestPolicyFooterDoesNotTriggerCooldown(t *testing.T) {
	if r := parseWHOIS("Expires on..............: 2028-Sep-13.\n% Queries subject to rate limits"); r.Expiry == 0 || r.Code != "" {
		t.Fatal(r)
	}
}

func TestWhoisBackoffSurvivesProcessRestart(t *testing.T) {
	store, e := db.Open(filepath.Join(t.TempDir(), "x"))
	if e != nil {
		t.Fatal(e)
	}
	defer store.Close()
	var calls atomic.Int32
	for range 2 {
		c := NewWithBackoff(store)
		c.dial = func(ctx context.Context, n, addr string) (net.Conn, error) {
			calls.Add(1)
			a, b := net.Pipe()
			go func() { defer b.Close(); bufio.NewReader(b).ReadString('\n'); fmt.Fprint(b, "Too many requests\r\n") }()
			return a, nil
		}
		if _, e := c.lookup(context.Background(), "registry.example.com", "example.com"); !errors.Is(e, rateLimited) {
			t.Fatal(e)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("restarted worker bypassed limit")
	}
}

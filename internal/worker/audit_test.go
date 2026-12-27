package worker

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/checker"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
)

func newStore(t *testing.T) *db.Store {
	t.Helper()
	s, e := db.Open(filepath.Join(t.TempDir(), "x"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	if e = s.User("u", "", false, ""); e != nil {
		t.Fatal(e)
	}
	return s
}

func addDue(t *testing.T, s *db.Store, name string, due int) {
	t.Helper()
	if _, e := s.Exec("INSERT INTO domains(user_id,name,created_at,next_check_at) VALUES('u',?,1,?)", name, due); e != nil {
		t.Fatal(e)
	}
}

func TestClaimIsolatesRegistriesAndSSL(t *testing.T) {
	s := newStore(t)
	// Far more than any fixed scan window, all due before the others.
	for i := range 300 {
		addDue(t, s, fmt.Sprintf("example%d.hk", i), 1)
	}
	addDue(t, s, "example.de", 2)
	addDue(t, s, "example.fr", 3)
	addDue(t, s, "example.it", 4)
	s.Exec("INSERT INTO ssl_targets(domain_id,host,created_at,next_check_at) VALUES(1,'example0.hk',1,5)")
	w := New(s, fake{}, 4, nil)
	var keys []string
	for _, want := range []string{"example0.hk", "example.de", "example.fr", "example0.hk"} {
		v, key := w.claim()
		if v == nil || v.String("host") != want {
			t.Fatal(v, want)
		}
		keys = append(keys, key)
	}
	if v, _ := w.claim(); v != nil {
		t.Fatal("last slot not kept for SSL", v)
	}
	s.Exec("UPDATE domains SET next_check_at=unixepoch()+500 WHERE name='example.de'")
	w.release(keys[1])
	if v, _ := w.claim(); v.String("host") != "example.it" {
		t.Fatal(v)
	}
	// A single worker still has to do both kinds.
	if v, _ := New(s, fake{}, 1, nil).claim(); v == nil {
		t.Fatal("single worker starved")
	}
}

type stuck struct{ ssl chan string }

func (stuck) Domain(ctx context.Context, _ string) checker.Result {
	<-ctx.Done()
	return checker.Result{Code: "timeout", Source: "whois"}
}

func (f stuck) SSL(_ context.Context, h string, _ int) checker.Result {
	f.ssl <- h
	return checker.Result{Source: "tls", Expiry: 2000000000}
}

func TestStuckRegistryFreesWorkerAndSparesSSL(t *testing.T) {
	s := newStore(t)
	for _, tld := range []string{"hk", "de", "ru"} {
		addDue(t, s, "example."+tld, 1)
	}
	s.Exec("INSERT INTO ssl_targets(domain_id,host,created_at,next_check_at) VALUES(1,'example.hk',1,2)")
	f := stuck{make(chan string, 1)}
	w := New(s, f, 2, nil)
	w.jobTimeout = 300 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	start := time.Now()
	go func() { w.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	select {
	case <-f.ssl:
		if time.Since(start) > 250*time.Millisecond {
			t.Error("SSL waited for registries")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("SSL starved")
	}
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var n int
		s.QueryRow("SELECT count(*) FROM domains WHERE last_error='timeout'").Scan(&n)
		if n == 3 {
			return
		}
		if time.Now().After(end) {
			t.Fatal("worker held by a stuck job", n)
		}
	}
}

func TestShortRateLimitIsNotHalfADay(t *testing.T) {
	for retry, low := range map[int64]int64{5: 60, 300: 300} {
		for range 20 {
			if d := delay(nil, checker.Result{Code: "rate_limited", RetryAfter: retry}, 1); d < low || d > low+30 {
				t.Fatal(retry, d)
			}
		}
	}
	if d := delay(nil, checker.Result{Code: "rate_limited"}, 1); d != 43200 {
		t.Fatal(d)
	}
}

func TestLimitedRegistryStillAllowsSSLChecks(t *testing.T) {
	s := newStore(t)
	id, e := s.Add("u", "example.com", true, 443, "")
	if e != nil {
		t.Fatal(e)
	}
	w := New(s, fake{}, 1, nil)
	s.Exec("UPDATE domains SET last_checked_at=unixepoch()-120,last_error='rate_limited',next_check_at=unixepoch()+43000")
	s.Exec("UPDATE ssl_targets SET last_checked_at=unixepoch()-120,next_check_at=unixepoch()+5000")
	if e = w.Queue("other", id, 0); e == nil {
		t.Fatal("ownership")
	}
	if e = w.Queue("u", id, 0); e != nil {
		t.Fatal(e)
	}
	d, e := s.Domain("u", id)
	if e != nil || d.Int("next_check_at") == 0 || d["ssl_targets"].([]db.Row)[0].Int("next_check_at") != 0 {
		t.Fatal("registry block bypassed or SSL not queued", d, e)
	}
	// Now the target's own cooldown counts, not the registry's twelve hours.
	var wait CooldownError
	if e = w.Queue("u", id, 0); !errors.As(e, &wait) || wait.RetryAfter != 60 {
		t.Fatal(e, wait)
	}
	s.Exec("UPDATE ssl_targets SET last_checked_at=unixepoch()-20,next_check_at=unixepoch()+5000")
	if e = w.Queue("u", id, 0); !errors.As(e, &wait) || wait.RetryAfter > 40 || wait.RetryAfter < 38 {
		t.Fatal(e, wait)
	}
	s.Exec("DELETE FROM ssl_targets")
	if e = w.Queue("u", id, 0); !errors.As(e, &wait) || wait.RetryAfter < 40000 {
		t.Fatal(e, wait)
	}
}

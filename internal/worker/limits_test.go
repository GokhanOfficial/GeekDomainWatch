package worker

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/checker"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
)

type counter struct {
	fake
	calls atomic.Int32
}

func (c *counter) Domain(context.Context, string) checker.Result {
	c.calls.Add(1)
	return checker.Result{Expiry: 2000000000, Registrar: "shared", Source: "whois"}
}

func TestShareAcrossUsersAndRestarts(t *testing.T) {
	s, e := db.Open(filepath.Join(t.TempDir(), "x"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	c := &counter{}
	insert := func(u string) {
		t.Helper()
		s.User(u, "", false, "")
		if _, e := s.Exec("INSERT INTO domains(user_id,name,notes,next_check_at,created_at) VALUES(?,'example.com',?,0,1)", u, u); e != nil {
			t.Fatal(e)
		}
	}
	insert("a")
	insert("b")
	run := func(want int) {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		w := New(s, c, 4, nil)
		done := make(chan struct{})
		go func() { w.Run(ctx); close(done) }()
		var n int
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); {
			s.QueryRow("SELECT count(*) FROM domains WHERE next_check_at>unixepoch() AND registrar='shared' AND user_id=notes").Scan(&n)
			if n == want {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
		<-done
		if n != want || c.calls.Load() != 1 {
			t.Fatalf("rows=%d external calls=%d", n, c.calls.Load())
		}
	}
	run(2)
	insert("c")
	run(3)
	w := New(s, c, 2, nil)
	if w.Queue("a", 1, 0) == nil {
		t.Error("cooldown bypass")
	}
	if w.Queue("b", 1, 0) == nil {
		t.Error("ownership bypass")
	}
	s.Exec("UPDATE domains SET last_checked_at=unixepoch()-120,last_error='rate_limited',next_check_at=unixepoch()+43000 WHERE id=1")
	if w.Queue("a", 1, 0) == nil {
		t.Fatal("manual bypass of registry backoff")
	}
}

func TestManualQueueIsIdempotentAndScoped(t *testing.T) {
	s, e := db.Open(filepath.Join(t.TempDir(), "x"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	s.User("a", "", false, "")
	s.User("b", "", false, "")
	id, e := s.Add("a", "example.com", true, 443, "")
	if e != nil {
		t.Fatal(e)
	}
	w := New(s, &counter{}, 2, nil)
	s.Exec("UPDATE domains SET next_check_at=unixepoch()+5000")
	s.Exec("UPDATE ssl_targets SET next_check_at=unixepoch()+5000")
	if w.Queue("b", id, 1) == nil {
		t.Error("wrong target owner")
	}
	if w.Queue("a", id, 0) != nil || !errors.Is(w.Queue("a", id, 0), ErrCooldown) {
		t.Fatal("duplicate queued")
	}
}

func TestCachedScheduleDoesNotSlide(t *testing.T) {
	s, e := db.Open(filepath.Join(t.TempDir(), "x"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	for _, u := range []string{"a", "b"} {
		s.User(u, "", false, "")
		if _, e = s.Add(u, "example.com", false, 443, ""); e != nil {
			t.Fatal(e)
		}
	}
	now := time.Now().Unix()
	s.Exec("UPDATE domains SET last_checked_at=?,next_check_at=?,expires_at=?,expiry_source='whois' WHERE id=1", now-3600, now+600, now+86400)
	c := &counter{}
	w := New(s, c, 2, nil)
	v, _ := w.claim()
	r, e := w.registration(context.Background(), v)
	if e != nil || c.calls.Load() != 0 {
		t.Fatal(e)
	}
	if e = w.save(v, "d:2", r, 0); e != nil {
		t.Fatal(e)
	}
	for range 30 {
		d, e := s.Domain("b", 2)
		if e != nil || d.Int("last_checked_at") != now-3600 || d.Int("next_check_at") != now+600 {
			t.Fatal(d, e)
		}
	}
}

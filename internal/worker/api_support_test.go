package worker

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/checker"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
)

// The UI detects the end of a check by a changed last_checked_at, so failed and
// cached results must move it too.
func TestLastCheckedMovesOnEveryResult(t *testing.T) {
	s, e := db.Open(filepath.Join(t.TempDir(), "x"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	for _, u := range []string{"a", "b"} {
		s.User(u, "", false, "")
		if _, e = s.Add(u, "example.com", true, 443, ""); e != nil {
			t.Fatal(e)
		}
	}
	w := New(s, &counter{}, 1, nil)
	read := func(table string, id int) db.Row {
		t.Helper()
		row, e := db.One(s, "SELECT last_checked_at,last_error FROM "+table+" WHERE id=?", id)
		if e != nil {
			t.Fatal(e)
		}
		return row
	}
	s.Exec("UPDATE domains SET last_checked_at=1000")
	s.Exec("UPDATE ssl_targets SET last_checked_at=1000")
	for _, v := range []db.Row{{"domain_id": int64(1), "target_id": nil}, {"domain_id": int64(1), "target_id": int64(1)}} {
		if e = w.save(v, "k", checker.Result{Code: "timeout"}, 0); e != nil {
			t.Fatal(e)
		}
	}
	for _, table := range []string{"domains", "ssl_targets"} {
		if r := read(table, 1); r.Int("last_checked_at") < time.Now().Unix()-5 || r.String("last_error") != "timeout" {
			t.Fatal(table, r)
		}
	}
	// A failed result shared by another account is copied with its own time.
	s.Exec("UPDATE domains SET last_checked_at=unixepoch()-30,next_check_at=unixepoch()+900,last_error='network' WHERE id=1")
	s.Exec("UPDATE domains SET next_check_at=0 WHERE id=2")
	v := db.Row{"domain_id": int64(2), "target_id": nil, "host": "example.com", "due": int64(0)}
	r, e := w.registration(context.Background(), v)
	if e != nil {
		t.Fatal(e)
	}
	if e = w.save(v, "d:2", r, 0); e != nil {
		t.Fatal(e)
	}
	got := read("domains", 2).Int("last_checked_at")
	if got == 1000 || got < time.Now().Unix()-40 {
		t.Fatal("cached result did not move last_checked_at", got)
	}
}

func TestCooldownRetryAfter(t *testing.T) {
	now := int64(10_000)
	for _, v := range []struct {
		last, next int64
		code       string
		want       int
	}{
		{now - 10, now + 500, "", 50},
		{0, 0, "", 60},
		{now - 600, 0, "", 60},
		{now - 600, now + 40_000, "rate_limited", 40_000},
		{now - 600, now + 40_000, "timeout", 0},
		{now - 60, now + 500, "", 0},
	} {
		e := cooldown(db.Row{"now": now, "last_checked_at": v.last, "next_check_at": v.next, "last_error": v.code})
		var wait CooldownError
		if v.want == 0 && e != nil || v.want != 0 && (!errors.As(e, &wait) || wait.RetryAfter != v.want || !errors.Is(e, ErrCooldown)) {
			t.Fatal(v, e)
		}
	}
}

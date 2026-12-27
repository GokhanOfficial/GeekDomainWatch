package worker

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/checker"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
)

type fake struct{ jobs chan string }

func (f fake) Domain(ctx context.Context, d string) checker.Result {
	f.jobs <- d
	return checker.Result{Code: "timeout", Source: "whois"}
}

func (f fake) SSL(ctx context.Context, d string, p int) checker.Result {
	f.jobs <- d
	return checker.Result{Source: "tls", Expiry: 2000000000, Trusted: true, Covers: true}
}

func TestScheduler(t *testing.T) {
	s, e := db.Open(filepath.Join(t.TempDir(), "x"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	s.User("u", "", false, "")
	s.Exec("INSERT INTO domains(user_id,name,created_at,next_check_at,expires_at,registrar) VALUES('u','old.example.com',1,1,123,'keep'),('u','example.com',1,1,123,'keep')")
	s.Exec("INSERT INTO ssl_targets(domain_id,host,created_at,next_check_at) VALUES(2,'api.example.com',1,1)")
	jobs := make(chan string, 10)
	w := New(s, fake{jobs}, 1, nil)
	if e = w.Queue("u", 2, 0); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() { w.Run(ctx); close(done) }()
	for i := range 3 {
		select {
		case name := <-jobs:
			if (i == 2) != (name == "old.example.com") {
				t.Fatal("priority", i, name)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timeout")
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		s.QueryRow("select count(*) from check_logs").Scan(&n)
		if n == 3 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	r, e := db.One(s, "select * from domains where id=2")
	if e != nil || r.Int("expires_at") != 123 || r.String("registrar") != "keep" || r.Int("fail_count") != 1 || r.String("last_error") != "timeout" || r.Int("next_check_at")-r.Int("last_checked_at") != 3600 || !s.Healthy(60) {
		t.Fatal(r, e)
	}
	r, e = db.One(s, "select * from ssl_targets")
	if e != nil || r.Int("expires_at") != 2000000000 || !r.Bool("chain_trusted") || !r.Bool("cert_covers_host") {
		t.Fatal(r, e)
	}
	var n int
	s.QueryRow("select count(*) from check_logs").Scan(&n)
	if n != 3 {
		t.Fatal(n)
	}
}

func TestBackoff(t *testing.T) {
	s := db.Settings{"check_interval_hours": "24", "fail_retry_hours": "6"}
	for _, v := range []struct {
		code  string
		fail  int64
		hours int64
	}{{"timeout", 1, 1}, {"network", 2, 6}, {"network", 3, 24}, {"no_expiry", 1, 24}, {"not_found", 1, 24}, {"rate_limited", 1, 12}} {
		if delay(s, v.code, v.fail) != v.hours*3600 {
			t.Fatal(v)
		}
	}
	distinct := map[int64]bool{}
	for range 50 {
		d := delay(s, "", 0)
		distinct[d] = true
		if d < 86400 || d > 90000 {
			t.Fatal(d)
		}
	}
	if len(distinct) < 2 {
		t.Fatal("no jitter")
	}
}

func TestPrivateSuffixClearsLegacyFailureWithoutEpochExpiry(t *testing.T) {
	s, err := db.Open(filepath.Join(t.TempDir(), "x"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.User("u", "", false, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Exec("INSERT INTO domains(user_id,name,created_at,next_check_at,fail_count,last_error) VALUES('u','example.com',1,1,2,'no_expiry')"); err != nil {
		t.Fatal(err)
	}
	w := New(s, fake{}, 1, nil)
	if err := w.save(db.Row{"domain_id": int64(1)}, "d:1", checker.Result{Source: "psl"}, 0); err != nil {
		t.Fatal(err)
	}
	row, err := db.One(s, "SELECT d.expires_at,d.expiry_source,d.fail_count,d.last_error,l.status,l.expires_at logged FROM domains d JOIN check_logs l ON l.domain_id=d.id")
	if err != nil || row["expires_at"] != nil || row["logged"] != nil || row.String("expiry_source") != "psl" || row.Int("fail_count") != 0 || row.String("last_error") != "" || row.String("status") != "ok" {
		t.Fatal(row, err)
	}
}

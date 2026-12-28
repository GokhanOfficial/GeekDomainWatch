package notify

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
)

func TestCatchUp(t *testing.T) {
	s, e := db.Open(filepath.Join(t.TempDir(), "x"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	s.User("u", "a@example.com", true, "")
	s.Exec("UPDATE user_notification_settings SET telegram_enabled=1,telegram_chat_id=123,email_enabled=1")
	s.Exec("INSERT INTO domains(user_id,name,expires_at,created_at,next_check_at) VALUES('u','example.com',?,1,1)", now+86400*5+10)
	s.Exec("INSERT INTO ssl_targets(domain_id,host,expires_at,created_at,next_check_at) VALUES(1,'example.com',?,1,1)", now-1)
	if e = Plan(s, now); e != nil {
		t.Fatal(e)
	}
	s.Exec("UPDATE domains SET expires_at=expires_at+3600")
	if e = Plan(s, now); e != nil {
		t.Fatal(e)
	}
	check := func(status string, want int) {
		t.Helper()
		var n int
		s.QueryRow("SELECT count(*) FROM notifications WHERE status=?", status).Scan(&n)
		if n != want {
			t.Fatal(status, n, want)
		}
	}
	check("pending", 4)
	check("skipped", 16)
	var n int
	s.QueryRow("SELECT count(*) FROM notifications WHERE status='pending' AND ((kind='ssl' AND threshold_days=0) OR (kind='domain' AND threshold_days=7))").Scan(&n)
	if n != 4 {
		t.Fatal(n)
	}
	calls := 0
	send := func(ctx context.Context, p db.Row, ch, text, body string) error {
		calls++
		if !strings.Contains(text, "example.com:443") || !strings.Contains(body, "example.com") {
			t.Error("incomplete digest")
		}
		if ch == "telegram" {
			return errors.New("private")
		}
		return nil
	}
	if e = Dispatch(context.Background(), s, now, send); e != nil {
		t.Fatal(e)
	}
	if calls != 2 {
		t.Fatal(calls)
	}
	check("sent", 2)
	check("pending", 2)
	row, e := db.One(s, "select * from notifications where status='pending'")
	if e != nil || row.Int("next_attempt_at") != now+60 || row.String("last_error") == "private" {
		t.Fatal(row, e)
	}
	Dispatch(context.Background(), s, now+59, send)
	if calls != 2 {
		t.Fatal("early retry")
	}
	if e = Plan(s, now+3*86400); e != nil {
		t.Fatal(e)
	}
	check("pending", 4)
	s.Exec("UPDATE domains SET expires_at=expires_at+31536000")
	if e = Plan(s, now); e != nil {
		t.Fatal(e)
	}
	check("pending", 1)
	Dispatch(context.Background(), s, now+8*86400, send)
	check("failed", 1)
}

func TestRemaining(t *testing.T) {
	if Remaining(101, 100) != 1 || Remaining(100, 100) != 0 || Remaining(1, 100) != 0 || Remaining(86501, 100) != 2 {
		t.Fatal("ceil")
	}
}

func TestChangedThresholdsDoNotDeliverStaleReminders(t *testing.T) {
	s, e := db.Open(filepath.Join(t.TempDir(), "x"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	now := time.Now().Unix()
	s.User("u", "a@example.com", true, "")
	s.Exec("UPDATE user_notification_settings SET email_enabled=1")
	id, e := s.Add("u", "example.com", true, 443, "")
	if e != nil {
		t.Fatal(e)
	}
	s.Exec("UPDATE domains SET expires_at=?", now+5*86400)
	s.Exec("UPDATE ssl_targets SET expires_at=?", now+5*86400)
	if e = Plan(s, now); e != nil {
		t.Fatal(e)
	}
	if e = s.SetDays("other", id, "domain", []int{1}); e == nil {
		t.Fatal("owner")
	}
	if e = s.SetDays("u", id, "domain", []int{1, 1}); e == nil {
		t.Fatal("invalid")
	}
	if e = s.SetDays("u", id, "domain", []int{1}); e != nil {
		t.Fatal(e)
	}
	if e = s.SetDays("u", 0, "ssl", []int{1}); e != nil {
		t.Fatal(e)
	}
	var n int
	if e = s.QueryRow("SELECT count(*) FROM notifications WHERE status='pending'").Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
	if e = s.SetDays("u", id, "domain", nil); e != nil {
		t.Fatal(e)
	}
	if e = Plan(s, now); e != nil {
		t.Fatal(e)
	}
	if e = s.QueryRow("SELECT count(*) FROM notifications WHERE status='pending' AND kind='domain'").Scan(&n); e != nil || n != 1 {
		t.Fatal(n, e)
	}
}

func TestManualExpiryDrivesReminders(t *testing.T) {
	s, err := db.Open(filepath.Join(t.TempDir(), "x"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.User("u", "a@example.com", true, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Exec("UPDATE user_notification_settings SET email_enabled=1"); err != nil {
		t.Fatal(err)
	}
	now := int64(2000000000)
	if _, err := s.Exec("INSERT INTO domains(user_id,name,expires_at,manual_expires_at,created_at,next_check_at) VALUES('u','example.com',?,?,1,1)", now+86400*200, now+86400*6); err != nil {
		t.Fatal(err)
	}
	if err := Plan(s, now); err != nil {
		t.Fatal(err)
	}
	row, err := db.One(s, "SELECT * FROM notifications WHERE status='pending'")
	if err != nil || row.Int("threshold_days") != 7 || row.Int("expires_at") != now+86400*6 {
		t.Fatal(row, err)
	}
}

// A new time zone or another source moves the same expiry by a day.
func TestShiftedDayDoesNotRepeatReminders(t *testing.T) {
	s, err := db.Open(filepath.Join(t.TempDir(), "x"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.User("u", "a@example.com", true, "")
	s.Exec("UPDATE user_notification_settings SET email_enabled=1")
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	expiry := now + 5*86400
	s.Exec("INSERT INTO domains(user_id,name,expires_at,created_at,next_check_at) VALUES('u','example.com',?,1,1)", expiry)
	plan := func(at, expiry int64, want int) {
		t.Helper()
		if _, err := s.Exec("UPDATE domains SET expires_at=?", expiry); err != nil {
			t.Fatal(err)
		}
		if err := Plan(s, at); err != nil {
			t.Fatal(err)
		}
		var n int
		if err := s.QueryRow("SELECT count(*) FROM notifications WHERE status='pending'").Scan(&n); err != nil || n != want {
			t.Fatal(n, want, err)
		}
	}
	plan(now, expiry, 1)
	// Not sent yet: the reminder moves along instead of getting lost.
	plan(now, expiry-86400, 1)
	plan(now, expiry, 1)
	s.Exec("UPDATE notifications SET status='sent' WHERE status='pending'")
	plan(now, expiry-86400, 0)
	plan(now, expiry+86400, 0)
	plan(now, expiry+3*3600, 0)
	// The next threshold is still due, and so is everything after a renewal.
	plan(now+4*86400, expiry-3600, 1)
	s.Exec("UPDATE notifications SET status='sent' WHERE status='pending'")
	plan(now+365*86400, expiry+365*86400, 1)

	// SSL certificates use immutable UTC NotAfter, so short-lived (<48h)
	// renewals still get their own reminders on a new UTC expiry_day.
	if _, err := s.Exec("INSERT INTO ssl_targets(domain_id,host,port,expires_at,created_at,next_check_at) VALUES(1,'example.com',443,?,1,1)", now+86400); err != nil {
		t.Fatal(err)
	}
	if err := Plan(s, now); err != nil {
		t.Fatal(err)
	}
	s.Exec("UPDATE notifications SET status='sent' WHERE kind='ssl' AND status='pending'")
	if _, err := s.Exec("UPDATE ssl_targets SET expires_at=?", now+2*86400); err != nil {
		t.Fatal(err)
	}
	if err := Plan(s, now+86400); err != nil {
		t.Fatal(err)
	}
	var sslPending int
	if err := s.QueryRow("SELECT count(*) FROM notifications WHERE kind='ssl' AND status='pending'").Scan(&sslPending); err != nil || sslPending != 1 {
		t.Fatal(sslPending, err)
	}
}

func TestPrunedRemindersAreNotRepeated(t *testing.T) {
	s, err := db.Open(filepath.Join(t.TempDir(), "x"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.User("u", "a@example.com", true, "")
	s.Exec("UPDATE user_notification_settings SET email_enabled=1")
	now := time.Now().Unix()
	for name, age := range map[string]int64{"old.example": 91, "recent.example": 80} {
		if _, err := s.Exec("INSERT INTO domains(user_id,name,expires_at,created_at,next_check_at) VALUES('u',?,?,1,1)", name, now-age*86400); err != nil {
			t.Fatal(err)
		}
	}
	// The renewed date falls on the same day as the pruned reminder's, but
	// a little inside the 90 days.
	pruned := now - 90*86400 - 1
	same := pruned - pruned%86400 + 86399
	s.Exec("INSERT INTO domains(user_id,name,expires_at,created_at,next_check_at) VALUES('u','edge.example',?,1,1)", same)
	id := int64(3)
	s.Exec("INSERT INTO notifications(user_id,domain_id,kind,channel,subject_key,expiry_day,expires_at,threshold_days,status,next_attempt_at,created_at) VALUES('u',?,'domain','email',?,?,?,0,'sent',0,1)", id, Subject(id, 0), Day(pruned), pruned)
	for range 2 {
		if err := s.Prune(); err != nil {
			t.Fatal(err)
		}
		if err := Plan(s, now); err != nil {
			t.Fatal(err)
		}
		s.Exec("UPDATE notifications SET status='sent' WHERE status='pending'")
	}
	rows, err := db.Rows(s, "SELECT DISTINCT d.name FROM notifications n JOIN domains d ON d.id=n.domain_id")
	if err != nil || len(rows) != 1 || rows[0].String("name") != "recent.example" {
		t.Fatal(rows, err)
	}
}

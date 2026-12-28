package db

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestStorage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.db")
	s, e := Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	for k, w := range map[string]string{"journal_mode": "wal", "foreign_keys": "1", "busy_timeout": "5000", "synchronous": "1", "user_version": "3"} {
		var v string
		if e := s.QueryRow("pragma " + k).Scan(&v); e != nil || v != w {
			t.Fatal(k, v, e)
		}
	}
	if e = s.User("u", "a@example.com", true, "A"); e != nil {
		t.Fatal(e)
	}
	if e = s.User("u", "b@example.com", false, "B"); e != nil {
		t.Fatal(e)
	}
	v, e := One(s, "select * from users join user_notification_settings on user_id=kratos_id")
	if e != nil || v["kratos_email_verified"] != false || v["kratos_email"] != "b@example.com" || v["locale"] != "tr" {
		t.Fatal(v, e)
	}
	if e = s.Tx(func(tx *sql.Tx) error { tx.Exec("delete from users"); return errors.New("stop") }); e == nil {
		t.Fatal("commit")
	}
	if e = s.Backup(filepath.Join(dir, "copy.db")); e != nil {
		t.Fatal(e)
	}
	cp, e := Open(filepath.Join(dir, "copy.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer cp.Close()
	if _, e = One(cp, "select * from users"); e != nil {
		t.Fatal(e)
	}
	if e = s.SetMeta("worker_heartbeat", "1"); e != nil || s.Healthy(300) {
		t.Fatal(e)
	}
	if e = s.Issue("u", "telegram_link", "first", "", time.Now().Unix()+60); e != nil {
		t.Fatal(e)
	}
	if e = s.Issue("u", "telegram_link", "second", "", time.Now().Unix()+60); e != nil {
		t.Fatal(e)
	}
	if e = s.Link("first", 10, "test"); e == nil {
		t.Fatal("old link")
	}
	if e = s.Link("second", 10, "test"); e != nil {
		t.Fatal(e)
	}
	if e = s.Link("second", 20, "test"); e == nil {
		t.Fatal("replay")
	}
	if e = s.Issue("u", "email_verify", "123456", "b@example.com", 1); e != nil {
		t.Fatal(e)
	}
	if s.Confirm("u", "123456") == nil {
		t.Fatal("expired")
	}
	if e = s.Prune(); e != nil {
		t.Fatal(e)
	}
	s.Exec("delete from users")
	if _, e = One(s, "select * from user_notification_settings"); !errors.Is(e, sql.ErrNoRows) {
		t.Fatal(e)
	}
}

func TestSettings(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "x"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	if e = s.Save(Settings{"smtp_enabled": "true"}); e != nil {
		t.Fatal(e)
	}
	v, e := SettingsOf(s)
	if e != nil || v.Int("default_domain_limit") != 25 || v["smtp_enabled"] != "true" {
		t.Fatal(e)
	}
	s.User("u", "a@example.com", true, "")
	p, e := Profile(s, "u")
	if e != nil || p.Email() != "a@example.com" {
		t.Fatal(e)
	}
}

func TestRejectPlaintextSettings(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "x"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	for _, key := range []string{"smtp_password_enc", "telegram_bot_token_enc"} {
		if e = s.Save(Settings{key: "plaintext"}); e == nil {
			t.Error("accepted plaintext", key)
		}
	}
}

func TestPruneOnlyStaleRecords(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "x"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	s.SetMeta("whois_until:registry.example.com", "1")
	s.SetMeta("whois_until:next.example.com", "4102444800")
	s.SetMeta("bot_last_update_id", "1")
	if e = s.Prune(); e != nil || s.Meta("whois_until:registry.example.com") != "" || s.Meta("whois_until:next.example.com") == "" || s.Meta("bot_last_update_id") != "1" {
		t.Fatal(e)
	}
}

func TestRefreshLegacyRegistrationsOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	d, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(initial); err != nil {
		t.Fatal(err)
	}
	_, err = d.Exec(`PRAGMA user_version=1;
INSERT INTO users(kratos_id,created_at,last_seen_at) VALUES('u',1,1);
INSERT INTO domains(user_id,name,created_at,next_check_at,expiry_source,last_error) VALUES
 ('u','example.com',1,100,'','no_expiry'),
 ('u','example.com.tr',1,100,'whois',''),
 ('u','example.net.tr',1,100,'whois','rate_limited'),
 ('u','example.org',1,100,'whois','');`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []int{2, 0} {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		var n int
		err = s.QueryRow("SELECT count(*) FROM domains WHERE next_check_at=0 AND id IN (1,2)").Scan(&n)
		if err != nil || n != want {
			t.Fatal(n, err)
		}
		if err = s.QueryRow("SELECT count(*) FROM domains WHERE next_check_at=0").Scan(&n); err != nil || n != want {
			t.Fatal(n, err)
		}
		if _, err = s.Exec("UPDATE domains SET next_check_at=100"); err != nil {
			t.Fatal(err)
		}
		s.Close()
	}
}

func TestPruneDropsOldHistory(t *testing.T) {
	s, e := Open(filepath.Join(t.TempDir(), "x"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	s.User("u", "", false, "")
	id, e := s.Add("u", "example.com", false, 443, "")
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now().Unix()
	for i, v := range []struct {
		age    int64
		status string
	}{{91, "sent"}, {91, "pending"}, {89, "sent"}} {
		at := now - v.age*86400
		if _, e = s.Exec("INSERT INTO check_logs(domain_id,kind,status,checked_at) VALUES(?,'domain','ok',?)", id, at); e != nil {
			t.Fatal(e)
		}
		if _, e = s.Exec("INSERT INTO notifications(user_id,domain_id,kind,channel,subject_key,expiry_day,expires_at,threshold_days,status,next_attempt_at,created_at) VALUES('u',?,'domain','email','d:1','x',?,?,?,0,1)", id, at, i, v.status); e != nil {
			t.Fatal(e)
		}
	}
	if e = s.Prune(); e != nil {
		t.Fatal(e)
	}
	var logs, notices int
	if e = s.QueryRow("SELECT (SELECT count(*) FROM check_logs),(SELECT count(*) FROM notifications)").Scan(&logs, &notices); e != nil || logs != 1 || notices != 2 {
		t.Fatal(logs, notices, e)
	}
}

func TestManualDateMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v2.db")
	d, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	stamp := time.Date(2032, 2, 29, 20, 59, 59, 0, time.UTC).Unix()
	if _, err = d.Exec(initial + registration + `PRAGMA user_version=2;
INSERT INTO users(kratos_id,timezone,created_at,last_seen_at) VALUES('a','Europe/Istanbul',1,1),('b','Not/AZone',1,1);`); err != nil {
		t.Fatal(err)
	}
	if _, err = d.Exec("INSERT INTO domains(user_id,name,created_at,next_check_at,manual_expires_at) VALUES('a','example.com',1,1,?),('b','example.com',1,1,?),('a','example.org',1,1,NULL)", stamp, stamp); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := Rows(s, "SELECT manual_expiry_date,manual_expires_at FROM domains ORDER BY id")
		if err != nil || rows[0]["manual_expiry_date"] != "2032-02-29" || rows[1]["manual_expiry_date"] != "2032-02-29" || rows[2]["manual_expiry_date"] != nil || rows[0].Int("manual_expires_at") != stamp {
			t.Fatal(rows, err)
		}
		s.Close()
	}
}

func TestEndOfDay(t *testing.T) {
	for _, tc := range []struct{ zone, date string }{
		{"UTC", "2032-02-29"},
		{"Europe/Istanbul", "2032-02-29"},
		{"America/Sao_Paulo", "2018-11-03"}, // the next midnight does not exist
		{"America/Sao_Paulo", "2018-11-04"}, // starts at 01:00
		{"America/Havana", "2027-11-07"},    // midnight happens twice
	} {
		loc, err := time.LoadLocation(tc.zone)
		if err != nil {
			t.Fatal(err)
		}
		at, err := EndOfDay(tc.date, loc)
		if err != nil || time.Unix(at, 0).In(loc).Format(time.DateOnly) != tc.date || time.Unix(at+3601, 0).In(loc).Format(time.DateOnly) == tc.date {
			t.Errorf("%v: %v %v", tc, time.Unix(at, 0).In(loc), err)
		}
	}
	for _, bad := range []string{"", "2030-02-29", "2030-2-3", "1969-12-31", "2030-01-01T00:00:00Z"} {
		if _, err := EndOfDay(bad, time.UTC); !errors.Is(err, ErrInput) {
			t.Errorf("%q accepted: %v", bad, err)
		}
	}
}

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
	for k, w := range map[string]string{"journal_mode": "wal", "foreign_keys": "1", "busy_timeout": "5000", "synchronous": "1", "user_version": "1"} {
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

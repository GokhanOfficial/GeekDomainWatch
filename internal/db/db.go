package db

import (
	"database/sql"
	_ "embed"
	"encoding/base64"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed 0001_init.sql
var initial string

//go:embed 0002_registration.sql
var registration string

//go:embed 0003_manual_date.sql
var manualDate string

type Store struct{ *sql.DB }
type Queryer interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
	Exec(string, ...any) (sql.Result, error)
}

func Open(path string) (*Store, error) {
	p, e := filepath.Abs(path)
	if e != nil {
		return nil, e
	}
	if e = os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		return nil, e
	}
	u := url.URL{Scheme: "file", Path: p}
	d, e := sql.Open("sqlite", u.String()+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_txlock=immediate")
	if e != nil {
		return nil, e
	}
	d.SetMaxOpenConns(8)
	s := &Store{d}
	e = s.Tx(func(tx *sql.Tx) error {
		var v int
		if e := tx.QueryRow("PRAGMA user_version").Scan(&v); e != nil {
			return e
		}
		if v > 3 {
			return errors.New("unsupported schema")
		}
		if v == 0 {
			if _, e := tx.Exec(initial); e != nil {
				return e
			}
		}
		if v < 2 {
			if _, e := tx.Exec(registration); e != nil {
				return e
			}
		}
		if v < 3 {
			if _, e := tx.Exec(manualDate); e != nil {
				return e
			}
			if e := fillManualDates(tx); e != nil {
				return e
			}
			if _, e := tx.Exec("PRAGMA user_version=3"); e != nil {
				return e
			}
		}
		// Refresh legacy results once through the normal worker. Keep the
		// rate limits and SSL jobs intact.
		res, e := tx.Exec("INSERT OR IGNORE INTO meta VALUES('psl_trabis_refresh', '1')")
		if e != nil {
			return e
		}
		if n, e := res.RowsAffected(); e != nil {
			return e
		} else if n > 0 {
			if _, e = tx.Exec(`UPDATE domains SET next_check_at=0
				WHERE (last_error='no_expiry' AND expiry_source='')
				   OR (last_error='' AND expiry_source='whois' AND registrar='' AND name LIKE '%.tr')`); e != nil {
				return e
			}
		}
		res, e = tx.Exec("INSERT OR IGNORE INTO meta VALUES('registry_v2_refresh', '1')")
		if e != nil {
			return e
		}
		if n, e := res.RowsAffected(); e != nil || n == 0 {
			return e
		}
		_, e = tx.Exec(`UPDATE domains SET next_check_at=0 WHERE last_error='no_expiry' AND expiry_source=''`)
		return e
	})
	if e != nil {
		d.Close()
		return nil, e
	}
	return s, nil
}

func (s *Store) Tx(fn func(*sql.Tx) error) error {
	t, e := s.Begin()
	if e != nil {
		return e
	}
	defer t.Rollback()
	if e = fn(t); e != nil {
		return e
	}
	return t.Commit()
}

func (s *Store) Backup(path string) error {
	p, e := filepath.Abs(path)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		return e
	}
	tmp := p + ".tmp-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	if _, e = s.Exec("VACUUM INTO ?", tmp); e != nil {
		_ = os.Remove(tmp)
		return e
	}
	if e = os.Chmod(tmp, 0600); e != nil {
		_ = os.Remove(tmp)
		return e
	}
	if e = os.Rename(tmp, p); e != nil {
		_ = os.Remove(tmp)
		return e
	}
	return nil
}

func (s *Store) Prune() error {
	_, e := s.Exec(`DELETE FROM meta WHERE key GLOB 'whois_until:*' AND cast(value AS integer)<=unixepoch();
DELETE FROM verification_tokens WHERE expires_at<=unixepoch() OR consumed_at IS NOT NULL;
DELETE FROM check_logs WHERE checked_at<unixepoch('now','-90 days');
DELETE FROM notifications WHERE status!='pending' AND expires_at<unixepoch('now','-90 days')`)
	return e
}

func (s *Store) SetMeta(key, value string) error {
	_, e := s.Exec("INSERT OR REPLACE INTO meta VALUES(?,?)", key, value)
	return e
}

func (s *Store) Meta(key string) string {
	var v string
	s.QueryRow("SELECT value FROM meta WHERE key=?", key).Scan(&v)
	return v
}

func (s *Store) Age(key string) int64 {
	v, _ := strconv.ParseInt(s.Meta(key), 10, 64)
	return time.Now().Unix() - v
}

func (s *Store) Healthy(maxAge int) bool {
	a := s.Age("worker_heartbeat")
	return a >= 0 && a <= int64(maxAge) && s.Ping() == nil
}

type Settings map[string]string

func (v Settings) Int(k string) int { i, _ := strconv.Atoi(v[k]); return i }

func SettingsOf(q Queryer) (Settings, error) {
	r, e := q.Query("SELECT key,value FROM system_settings")
	if e != nil {
		return nil, e
	}
	defer r.Close()
	v := Settings{}
	for r.Next() {
		var k, a string
		if e = r.Scan(&k, &a); e != nil {
			return nil, e
		}
		v[k] = a
	}
	return v, r.Err()
}

func (s *Store) Save(v Settings) error {
	return s.Tx(func(t *sql.Tx) error {
		for k, x := range v {
			if (k == "telegram_bot_token_enc" || k == "smtp_password_enc") && x != "" {
				body, ok := strings.CutPrefix(x, "enc:v1:")
				ciphertext, e := base64.StdEncoding.DecodeString(body)
				if !ok || e != nil || len(ciphertext) < 28 {
					return errors.New("invalid encrypted setting")
				}
			}
			if _, e := t.Exec("INSERT OR REPLACE INTO system_settings VALUES(?,?,unixepoch())", k, x); e != nil {
				return e
			}
		}
		return nil
	})
}

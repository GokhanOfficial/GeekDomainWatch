package db

import (
	"database/sql"
	"errors"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/crypto"
)

var ErrDisabled = errors.New("account disabled")

func (s *Store) User(id, email string, verified bool, name string) error {
	return s.Tx(func(t *sql.Tx) error {
		_, e := t.Exec(`INSERT INTO users(kratos_id,kratos_email,kratos_email_verified,display_name,created_at,last_seen_at) VALUES(?,?,?,?,unixepoch(),unixepoch())
 ON CONFLICT(kratos_id) DO UPDATE SET kratos_email=excluded.kratos_email,kratos_email_verified=excluded.kratos_email_verified,display_name=excluded.display_name,last_seen_at=excluded.last_seen_at`, id, email, verified, name)
		if e != nil {
			return e
		}
		_, e = t.Exec("INSERT OR IGNORE INTO user_notification_settings(user_id,updated_at) VALUES(?,unixepoch())", id)
		return e
	})
}

func Profile(q Queryer, id string) (Row, error) {
	return One(q, `SELECT u.*,n.*,telegram_chat_id IS NOT NULL telegram_linked, custom_email_verified_at IS NOT NULL custom_email_verified,
 (SELECT count(*) FROM domains WHERE user_id=u.kratos_id) domain_count,
 coalesce(domain_limit_override,cast((SELECT value FROM system_settings WHERE key='default_domain_limit') as integer)) domain_limit,
 coalesce(target_limit_override,cast((SELECT value FROM system_settings WHERE key='default_target_limit') as integer)) target_limit
 FROM users u JOIN user_notification_settings n ON n.user_id=u.kratos_id WHERE kratos_id=?`, id)
}

func (p Row) Email() string {
	if p.String("email_mode") == "custom" {
		if p.Bool("custom_email_verified") {
			return p.String("custom_email")
		}
		return ""
	}
	if p.Bool("kratos_email_verified") {
		return p.String("kratos_email")
	}
	return ""
}

func hash(id, purpose, token string) string {
	if purpose == "email_verify" {
		token = id + "\x00" + token
	}
	return crypto.Hash(token)
}

func (s *Store) Issue(id, purpose, token, payload string, expires int64) error {
	return s.Tx(func(t *sql.Tx) error {
		if _, e := t.Exec("DELETE FROM verification_tokens WHERE user_id=? AND purpose=?", id, purpose); e != nil {
			return e
		}
		_, e := t.Exec("INSERT INTO verification_tokens(user_id,purpose,token_hash,payload,expires_at,created_at) VALUES(?,?,?,?,?,unixepoch())", id, purpose, hash(id, purpose, token), payload, expires)
		return e
	})
}

func (s *Store) consume(id, purpose, token string, apply func(*sql.Tx, string, string) error) error {
	return s.Tx(func(t *sql.Tx) error {
		var uid, payload string
		e := t.QueryRow(`UPDATE verification_tokens SET consumed_at=unixepoch() WHERE purpose=? AND token_hash=? AND consumed_at IS NULL AND expires_at>unixepoch() AND (?='' OR user_id=?) AND user_id IN (SELECT kratos_id FROM users WHERE disabled_at IS NULL) RETURNING user_id,payload`, purpose, hash(id, purpose, token), id, id).Scan(&uid, &payload)
		if e != nil {
			return e
		}
		return apply(t, uid, payload)
	})
}

func (s *Store) Link(token string, chat int64, name string) error {
	return s.consume("", "telegram_link", token, func(t *sql.Tx, id, _ string) error {
		_, e := t.Exec(`UPDATE user_notification_settings SET telegram_chat_id=?,telegram_username=?,telegram_linked_at=unixepoch(),telegram_blocked=0,updated_at=unixepoch() WHERE user_id=?`, chat, name, id)
		return e
	})
}

func (s *Store) Confirm(id, code string) error {
	var miss bool
	e := s.Tx(func(t *sql.Tx) error {
		var uid, payload string
		e := t.QueryRow(`UPDATE verification_tokens SET consumed_at=unixepoch() WHERE purpose='email_verify' AND token_hash=? AND consumed_at IS NULL AND expires_at>unixepoch() AND user_id=? AND user_id IN (SELECT kratos_id FROM users WHERE disabled_at IS NULL) RETURNING user_id,payload`, hash(id, "email_verify", code), id).Scan(&uid, &payload)
		if errors.Is(e, sql.ErrNoRows) {
			// Persist failed attempt count and burn the token after 5 wrong guesses.
			if _, ue := t.Exec(`UPDATE verification_tokens
 SET failed_attempts=failed_attempts+1,
     consumed_at=CASE WHEN failed_attempts+1>=5 THEN unixepoch() ELSE consumed_at END
 WHERE user_id=? AND purpose='email_verify' AND consumed_at IS NULL AND expires_at>unixepoch()`, id); ue != nil {
				return ue
			}
			miss = true
			return nil
		}
		if e != nil {
			return e
		}
		_, e = t.Exec(`UPDATE user_notification_settings SET custom_email=?,custom_email_verified_at=unixepoch(),email_mode='custom',updated_at=unixepoch() WHERE user_id=?`, payload, uid)
		return e
	})
	if e != nil {
		return e
	}
	if miss {
		return sql.ErrNoRows
	}
	return nil
}

// ClearUserData deletes all user-owned records and resets notification preferences,
// while preserving admin-managed quota overrides and suspension state.
func (s *Store) ClearUserData(id string, allowDisabled bool) error {
	return s.Tx(func(t *sql.Tx) error {
		var disabled sql.NullInt64
		if e := t.QueryRow("SELECT disabled_at FROM users WHERE kratos_id=?", id).Scan(&disabled); e != nil {
			return e
		}
		if disabled.Valid && !allowDisabled {
			return ErrDisabled
		}
		for _, stmt := range []string{
			"DELETE FROM domains WHERE user_id=?",
			"DELETE FROM verification_tokens WHERE user_id=?",
			"DELETE FROM notifications WHERE user_id=?",
			`UPDATE user_notification_settings
 SET telegram_enabled=0,telegram_chat_id=NULL,telegram_username='',telegram_linked_at=NULL,telegram_blocked=0,
     email_enabled=0,email_mode='kratos',custom_email='',custom_email_verified_at=NULL,
     default_domain_days_json='[90,30,14,7,3,1]',default_ssl_days_json='[30,14,7,3,1]',updated_at=unixepoch()
 WHERE user_id=?`,
			"UPDATE users SET timezone='UTC',locale='tr' WHERE kratos_id=?",
		} {
			if _, e := t.Exec(stmt, id); e != nil {
				return e
			}
		}
		return nil
	})
}

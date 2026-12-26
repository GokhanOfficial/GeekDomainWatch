package db

import (
	"database/sql"
	"encoding/json"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/domain"
)

// SetDays changes a default (id=0) or an individual override (nil to inherit).
// Reconcile only pending reminders and keep sent/skipped history for deduplication.
func (s *Store) SetDays(uid string, id int64, kind string, days []int) error {
	if kind != "domain" && kind != "ssl" || id < 0 {
		return ErrInput
	}
	var value any
	if days != nil || id == 0 {
		normalized, e := domain.Days(days)
		if e != nil {
			return ErrInput
		}
		b, e := json.Marshal(normalized)
		if e != nil {
			return e
		}
		value = string(b)
	}
	return s.Tx(func(tx *sql.Tx) error {
		var e error
		if id == 0 {
			e = affected(tx.Exec("UPDATE user_notification_settings SET default_"+kind+"_days_json=?,updated_at=unixepoch() WHERE user_id=?", value, uid))
		} else {
			e = affected(tx.Exec("UPDATE domains SET custom_"+kind+"_days_json=? WHERE user_id=? AND id=?", value, uid, id))
		}
		if e != nil {
			return e
		}
		_, e = tx.Exec(`DELETE FROM notifications AS n
 WHERE n.user_id=? AND (?=0 OR n.domain_id=?) AND n.kind=? AND n.status='pending'
 AND n.threshold_days>0 AND n.threshold_days NOT IN (
 SELECT j.value FROM domains d JOIN user_notification_settings u ON u.user_id=d.user_id,
 json_each(CASE WHEN n.kind='ssl' THEN coalesce(d.custom_ssl_days_json,u.default_ssl_days_json)
 ELSE coalesce(d.custom_domain_days_json,u.default_domain_days_json) END) j WHERE d.id=n.domain_id)`, uid, id, id, kind)
		return e
	})
}

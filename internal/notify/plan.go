package notify

import (
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
)

const (
	day = 86400
	// Sent reminders are pruned this long after the expiry, see db.Prune.
	retention = 90 * day
	// Dates closer than this are the same expiry: a new time zone or another
	// source moves it by up to a day, a renewal by far more.
	sameExpiry = 2 * day
)

func Remaining(expiry, now int64) int { return int(max(0, (expiry-now+day-1)/day)) }

func Day(t int64) string { return time.Unix(t, 0).UTC().Format(time.DateOnly) }

func Subject(d, t int64) string {
	if t != 0 {
		return fmt.Sprintf("t:%d", t)
	}
	return fmt.Sprintf("d:%d", d)
}

func enabled(p db.Row, ch string) bool {
	if ch == "telegram" {
		return p.Bool("telegram_enabled") && p.Bool("telegram_linked") && !p.Bool("telegram_blocked")
	}
	return p.Bool("email_enabled") && p.Email() != ""
}

func Plan(s *db.Store, now int64) error {
	return s.Tx(func(tx *sql.Tx) error {
		subjects, e := db.Rows(tx, `SELECT d.id domain_id,NULL target_id,d.user_id,coalesce(d.manual_expires_at,d.expires_at) expires_at,d.custom_domain_days_json custom_days_json,'domain' kind FROM domains d WHERE notify_paused=0 AND coalesce(d.manual_expires_at,d.expires_at) IS NOT NULL
 UNION ALL SELECT d.id,t.id,d.user_id,t.expires_at,d.custom_ssl_days_json,'ssl' FROM ssl_targets t JOIN domains d ON t.domain_id=d.id WHERE notify_paused=0 AND t.expires_at IS NOT NULL`)
		if e != nil {
			return e
		}
		profiles := map[string]db.Row{}
		for _, v := range subjects {
			uid := v.String("user_id")
			p := profiles[uid]
			if p == nil {
				p, e = db.Profile(tx, uid)
				if e != nil {
					return e
				}
				profiles[uid] = p
			}
			if p["disabled_at"] != nil {
				continue
			}
			key := Subject(v.Int("domain_id"), v.Int("target_id"))
			expiry := v.Int("expires_at")
			date := Day(expiry)
			if _, e = tx.Exec("DELETE FROM notifications WHERE subject_key=? AND expiry_day<>? AND status='pending'", key, date); e != nil {
				return e
			}
			// Pruning removed the proof that these were announced. Reminders are
			// matched by day, so any moment of the expiry day counts.
			if expiry-expiry%day < now-retention {
				continue
			}
			days := v.Days("custom_days")
			if days == nil {
				days = p.Days("default_" + v.String("kind") + "_days")
			}
			remaining := Remaining(expiry, now)
			if remaining > 365 {
				continue
			}
			days = slices.Clone(days)
			if remaining == 0 {
				days = append(days, 0)
			}
			slices.Sort(days)
			for _, ch := range []string{"telegram", "email"} {
				if !enabled(p, ch) {
					continue
				}
				var previous int
				if v.String("kind") == "domain" {
					e = tx.QueryRow("SELECT coalesce(min(threshold_days),366) FROM notifications WHERE subject_key=? AND abs(expires_at-?)<? AND channel=?", key, expiry, sameExpiry, ch).Scan(&previous)
				} else {
					e = tx.QueryRow("SELECT coalesce(min(threshold_days),366) FROM notifications WHERE subject_key=? AND expiry_day=? AND channel=?", key, date, ch).Scan(&previous)
				}
				if e != nil {
					return e
				}
				status := "pending"
				for _, threshold := range days {
					if threshold < remaining || threshold >= previous {
						continue
					}
					_, e = tx.Exec(`INSERT INTO notifications(user_id,domain_id,target_id,kind,channel,subject_key,expiry_day,expires_at,threshold_days,status,next_attempt_at,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, uid, v["domain_id"], v["target_id"], v["kind"], ch, key, date, expiry, threshold, status, now, now)
					if e != nil {
						return e
					}
					status = "skipped"
				}
			}
		}
		return nil
	})
}

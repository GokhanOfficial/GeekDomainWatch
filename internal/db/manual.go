package db

import (
	"database/sql"
	"time"
)

// EndOfDay returns the last second of a YYYY-MM-DD calendar day in loc.
func EndOfDay(date string, loc *time.Location) (int64, error) {
	// Checked in UTC: a zone's DST change may skip local midnight.
	d, e := time.Parse(time.DateOnly, date)
	if e != nil || d.Year() < 1970 || d.Format(time.DateOnly) != date {
		return 0, ErrInput
	}
	return time.Date(d.Year(), d.Month(), d.Day()+1, 0, 0, 0, 0, loc).Add(-time.Second).Unix(), nil
}

// Zone loads an account's timezone, or UTC if it is unknown.
func Zone(name string) *time.Location {
	loc, e := time.LoadLocation(name)
	if e != nil {
		return time.UTC
	}
	return loc
}

// fillManualDates derives the day for rows written before it was stored.
func fillManualDates(tx *sql.Tx) error {
	rows, e := Rows(tx, "SELECT d.id,d.manual_expires_at,u.timezone FROM domains d JOIN users u ON u.kratos_id=d.user_id WHERE d.manual_expires_at IS NOT NULL")
	if e != nil {
		return e
	}
	for _, r := range rows {
		date := time.Unix(r.Int("manual_expires_at"), 0).In(Zone(r.String("timezone"))).Format(time.DateOnly)
		if _, e = tx.Exec("UPDATE domains SET manual_expiry_date=? WHERE id=?", date, r["id"]); e != nil {
			return e
		}
	}
	return nil
}

// SetManualExpiry stores the user's own expiry day, or removes it for nil.
func SetManualExpiry(tx *sql.Tx, uid string, id int64, date *string) error {
	var day, stamp any
	if date != nil {
		var zone string
		if e := tx.QueryRow("SELECT timezone FROM users WHERE kratos_id=?", uid).Scan(&zone); e != nil {
			return e
		}
		at, e := EndOfDay(*date, Zone(zone))
		if e != nil {
			return e
		}
		day, stamp = *date, at
	}
	if _, e := tx.Exec("UPDATE domains SET manual_expiry_date=?,manual_expires_at=? WHERE id=? AND user_id=?", day, stamp, id, uid); e != nil {
		return e
	}
	return dropStaleReminders(tx, uid, id)
}

// dropStaleReminders removes pending domain reminders for a date that is no
// longer the effective one.
func dropStaleReminders(tx *sql.Tx, uid string, id int64) error {
	_, e := tx.Exec(`DELETE FROM notifications WHERE domain_id=? AND user_id=? AND kind='domain' AND status='pending'
 AND expires_at IS NOT (SELECT coalesce(manual_expires_at,expires_at) FROM domains WHERE id=? AND user_id=?)`, id, uid, id, uid)
	return e
}

// SetPreferences saves the locale and timezone. Manual expiry days keep their
// calendar date, so a new zone moves the moment they end.
func (s *Store) SetPreferences(uid, zone, locale string) error {
	return s.Tx(func(tx *sql.Tx) error {
		var old string
		if e := tx.QueryRow("SELECT timezone FROM users WHERE kratos_id=?", uid).Scan(&old); e != nil {
			return e
		}
		if _, e := tx.Exec("UPDATE users SET timezone=?,locale=? WHERE kratos_id=?", zone, locale, uid); e != nil || zone == old {
			return e
		}
		rows, e := Rows(tx, "SELECT id,manual_expiry_date FROM domains WHERE user_id=? AND manual_expiry_date IS NOT NULL", uid)
		if e != nil {
			return e
		}
		for _, r := range rows {
			date := r.String("manual_expiry_date")
			if e = SetManualExpiry(tx, uid, r.Int("id"), &date); e != nil {
				return e
			}
		}
		return nil
	})
}

package worker

import (
	"context"
	"database/sql"
	"errors"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/checker"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
)

var ErrCooldown = errors.New("check cooldown")

// CooldownError says how long a manual check has to wait. It matches ErrCooldown.
type CooldownError struct{ RetryAfter int }

func (e CooldownError) Error() string { return ErrCooldown.Error() }

func (e CooldownError) Is(target error) bool { return target == ErrCooldown }

// cooldown reads last_checked_at, next_check_at, last_error and the database clock.
// A next_check_at of zero marks a check that is already queued.
func cooldown(row db.Row) error {
	now, next := row.Int("now"), row.Int("next_check_at")
	wait := row.Int("last_checked_at") + 60 - now
	if next == 0 && wait <= 0 {
		wait = 60
	}
	if row.String("last_error") == "rate_limited" {
		wait = max(wait, next-now)
	}
	if wait > 0 {
		return CooldownError{RetryAfter: int(wait)}
	}
	return nil
}

// Copy only public registry data. Retain the original timestamps so subsequent
// reads or new subscribers can never extend the lifetime of a cached result.
func (w *Worker) registration(ctx context.Context, v db.Row) (checker.Result, error) {
	row, e := db.One(w.s, `SELECT expires_at,expiry_source,registrar,last_checked_at,next_check_at,last_error
 FROM domains WHERE name=? AND id<>? AND last_checked_at IS NOT NULL AND next_check_at>unixepoch()
 AND (last_error='rate_limited' OR last_checked_at>unixepoch()-60
 OR (last_error='' AND (?<>0 OR (SELECT last_checked_at FROM domains WHERE id=?) IS NULL)))
 ORDER BY last_checked_at DESC LIMIT 1`, v["host"], v["domain_id"], v["due"], v["domain_id"])
	if errors.Is(e, sql.ErrNoRows) {
		return w.scanner.Domain(ctx, v.String("host")), nil
	}
	if e != nil {
		return checker.Result{}, e
	}
	v["cached_at"] = row["last_checked_at"]
	v["cached_until"] = row["next_check_at"]
	return checker.Result{Expiry: row.Int("expires_at"), Source: row.String("expiry_source"), Registrar: row.String("registrar"), Code: row.String("last_error")}, nil
}

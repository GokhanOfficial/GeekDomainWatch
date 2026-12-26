package notify

import (
	"context"
	"database/sql"
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/telegram"
)

type Sender func(context.Context, db.Row, string, string, string) error

func digest(p db.Row, items []db.Row) (string, string) {
	var plain, rich strings.Builder
	title := "Expiry reminders"
	if p.String("locale") == "tr" {
		title = "Son kullanma tarihleri"
	}
	fmt.Fprintln(&plain, title)
	fmt.Fprintf(&rich, "<b>%s</b>\n", title)
	tz, e := time.LoadLocation(p.String("timezone"))
	if e != nil {
		tz = time.UTC
	}
	for _, r := range items {
		subject := r.String("name")
		if r["target_id"] != nil {
			subject = fmt.Sprintf("%s:%d", r.String("host"), r.Int("port"))
		}
		line := fmt.Sprintf("%s · %s · %s", strings.ToUpper(r.String("kind")), subject, time.Unix(r.Int("expires_at"), 0).In(tz).Format("2006-01-02 15:04 MST"))
		fmt.Fprintln(&plain, line)
		fmt.Fprintln(&rich, html.EscapeString(line))
	}
	return plain.String(), rich.String()
}

func Dispatch(ctx context.Context, s *db.Store, now int64, send Sender) error {
	if _, e := s.Exec(`UPDATE notifications SET status='failed',last_error='expired' WHERE status='pending' AND created_at+604800<? AND expires_at+604800<?`, now, now); e != nil {
		return e
	}
	pending, e := db.Rows(s, `SELECT n.*,d.name,t.host,t.port FROM notifications n JOIN domains d ON n.domain_id=d.id LEFT JOIN ssl_targets t ON n.target_id=t.id WHERE n.status='pending' AND next_attempt_at<=? AND d.notify_paused=0 ORDER BY n.expires_at,n.id`, now)
	if e != nil {
		return e
	}
	type group struct{ user, channel string }
	groups := map[group][]db.Row{}
	for _, r := range pending {
		k := group{r.String("user_id"), r.String("channel")}
		groups[k] = append(groups[k], r)
	}
	for k, items := range groups {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		p, e := db.Profile(s, k.user)
		if e != nil || p["disabled_at"] != nil || !enabled(p, k.channel) {
			continue
		}
		text, body := digest(p, items)
		failure := send(ctx, p, k.channel, text, body)
		if e = s.Tx(func(tx *sql.Tx) error {
			for _, r := range items {
				status, code, next := "sent", "", now
				var sent any = now
				if failure != nil {
					delays := []int64{60, 300, 900, 3600, 21600, 43200}
					next += max(delays[min(r.Int("attempts"), 5)], int64(telegram.Retry(failure)))
					sent = nil
					status = "pending"
					code = "delivery_failed"
					if telegram.Blocked(failure) {
						status = "failed"
						code = "blocked"
					} else if r.Int("attempts")+1 >= 6 {
						status = "failed"
					}
				}
				if _, e := tx.Exec(`UPDATE notifications SET status=?,last_error=?,attempts=attempts+1,next_attempt_at=?,sent_at=? WHERE id=? AND status='pending'`, status, code, next, sent, r["id"]); e != nil {
					return e
				}
			}
			return nil
		}); e != nil {
			return e
		}
	}
	return nil
}

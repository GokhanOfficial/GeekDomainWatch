package worker

import (
	"context"
	"database/sql"
	"log/slog"
	"math/rand/v2"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/checker"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/notify"
)

type Scanner interface {
	Domain(context.Context, string) checker.Result
	SSL(context.Context, string, int) checker.Result
}

type sslMemo struct {
	res   checker.Result
	until time.Time
}

// jobTimeout bounds one check, so an unresponsive registry cannot hold a worker.
const jobTimeout = time.Minute

type Worker struct {
	s          *db.Store
	scanner    Scanner
	n          int
	send       notify.Sender
	wake       chan struct{}
	jobTimeout time.Duration
	mu         sync.Mutex
	busy       map[string]bool
	domainJobs int // busy keys that are registrations
	sslCache   map[string]sslMemo
}

func New(s *db.Store, c Scanner, n int, send notify.Sender) *Worker {
	return &Worker{s: s, scanner: c, n: n, send: send, wake: make(chan struct{}, n), jobTimeout: jobTimeout, busy: map[string]bool{}, sslCache: map[string]sslMemo{}}
}

func (w *Worker) signal() {
	for range w.n {
		select {
		case w.wake <- struct{}{}:
		default:
			return
		}
	}
}

// Wake tells idle checkers that new due rows were committed.
func (w *Worker) Wake() { w.signal() }

// A zero due time marks durable manual work. Only wake workers after commit.
func (w *Worker) Queue(uid string, d, target int64) error {
	e := w.s.Tx(func(tx *sql.Tx) error {
		if target == 0 {
			row, e := db.One(tx, "SELECT last_checked_at,next_check_at,last_error,unixepoch() now FROM domains WHERE id=? AND user_id=?", d, uid)
			if e != nil {
				return e
			}
			if e := cooldown(row); e != nil {
				if row.String("last_error") == "rate_limited" {
					return queueTargets(tx, d, e)
				}
				return e
			}
			if _, e := tx.Exec("UPDATE domains SET next_check_at=0 WHERE id=? AND user_id=?", d, uid); e != nil {
				return e
			}
		}
		if target != 0 {
			row, e := db.One(tx, `SELECT t.last_checked_at,t.next_check_at,unixepoch() now FROM ssl_targets t JOIN domains d ON t.domain_id=d.id WHERE d.user_id=? AND d.id=? AND t.id=?`, uid, d, target)
			if e != nil {
				return e
			}
			if e := cooldown(row); e != nil {
				return e
			}
		}
		_, e := tx.Exec("UPDATE ssl_targets SET next_check_at=0 WHERE domain_id=? AND (?=0 OR id=?) AND domain_id IN (SELECT id FROM domains WHERE user_id=?)", d, target, target, uid)
		return e
	})
	if e == nil {
		w.signal()
	}
	return e
}

func (w *Worker) Run(ctx context.Context) {
	var wg sync.WaitGroup
	defer wg.Wait()
	for range w.n {
		wg.Add(1)
		go func() { defer wg.Done(); w.runChecks(ctx) }()
	}
	if w.send != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tick := time.NewTicker(time.Minute)
			defer tick.Stop()
			for ctx.Err() == nil {
				now := time.Now().Unix()
				e := notify.Plan(w.s, now)
				if e == nil {
					e = notify.Dispatch(ctx, w.s, now, w.send)
				}
				if e != nil && ctx.Err() == nil {
					slog.Error("notification cycle failed")
				}
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
				}
			}
		}()
	}
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	var pruneAt time.Time
	for {
		now := time.Now()
		if now.After(pruneAt) {
			if w.s.Prune() != nil {
				slog.Error("pruning failed")
			}
			pruneAt = now.Add(24 * time.Hour)
		}
		if w.s.SetMeta("worker_heartbeat", strconv.FormatInt(now.Unix(), 10)) != nil {
			slog.Error("heartbeat failed")
		}
		w.signal()
		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
		}
	}
}

const registrationKey = "registration:"

// claim picks the most urgent due check that may run now. Registries answer one
// query at a time, so each TLD gets a single registration job, and one worker
// is kept free of them: slow registries must not hold up certificate checks.
func (w *Worker) claim() (db.Row, string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	// Unlimited, but read only up to the first match. A fixed window could be
	// filled by a single busy TLD.
	rows, e := w.s.Query(`SELECT d.id domain_id,NULL target_id,d.name host,0 port,d.next_check_at due FROM domains d JOIN users u ON d.user_id=u.kratos_id WHERE ?1 AND d.next_check_at<=unixepoch() AND u.disabled_at IS NULL
 UNION ALL SELECT d.id,t.id,t.host,t.port,t.next_check_at FROM ssl_targets t JOIN domains d ON t.domain_id=d.id JOIN users u ON d.user_id=u.kratos_id WHERE t.next_check_at<=unixepoch() AND u.disabled_at IS NULL ORDER BY due`, w.domainJobs < max(1, w.n-1))
	if e == nil {
		defer rows.Close()
		for rows.Next() {
			var domainID, port, due int64
			var target sql.NullInt64
			var host string
			if e = rows.Scan(&domainID, &target, &host, &port, &due); e != nil {
				break
			}
			v := db.Row{"domain_id": domainID, "target_id": nil, "host": host, "port": port, "due": due}
			key := registrationKey + host[strings.LastIndexByte(host, '.')+1:]
			if target.Valid {
				v["target_id"] = target.Int64
				key = notify.Subject(domainID, target.Int64)
			}
			if w.busy[key] {
				continue
			}
			w.busy[key] = true
			if !target.Valid {
				w.domainJobs++
			}
			return v, key
		}
		if e == nil {
			e = rows.Err()
		}
	}
	if e != nil {
		slog.Error("reading due checks failed")
	}
	return nil, ""
}

// release frees a claimed key. That may unblock a job which the idle workers
// passed over, so one of them looks again.
func (w *Worker) release(key string) {
	w.mu.Lock()
	delete(w.busy, key)
	if strings.HasPrefix(key, registrationKey) {
		w.domainJobs--
	}
	w.mu.Unlock()
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *Worker) runChecks(ctx context.Context) {
	for ctx.Err() == nil {
		v, key := w.claim()
		if v == nil {
			select {
			case <-ctx.Done():
				return
			case <-w.wake:
				continue
			}
		}
		start := time.Now()
		job, cancel := context.WithTimeout(ctx, w.jobTimeout)
		var result checker.Result
		var e error
		if v["target_id"] == nil {
			result, e = w.registration(job, v)
		} else {
			result = w.checkSSL(job, v.String("host"), int(v.Int("port")), v.Int("due") == 0)
		}
		cancel()
		if ctx.Err() != nil {
			return
		}
		if e == nil {
			e = w.save(v, notify.Subject(v.Int("domain_id"), v.Int("target_id")), result, time.Since(start))
		}
		w.release(key)
		if e != nil {
			slog.Error("storing result failed")
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
	}
}

func (w *Worker) checkSSL(ctx context.Context, host string, port int, manual bool) checker.Result {
	key := host + ":" + strconv.Itoa(port)
	now := time.Now()
	if !manual {
		w.mu.Lock()
		if m, ok := w.sslCache[key]; ok && now.Before(m.until) {
			w.mu.Unlock()
			return m.res
		}
		w.mu.Unlock()
	}
	res := w.scanner.SSL(ctx, host, port)
	if ctx.Err() != nil || res.Code != "" {
		return res
	}
	w.mu.Lock()
	if len(w.sslCache) >= 4096 {
		for k, v := range w.sslCache {
			if !now.Before(v.until) {
				delete(w.sslCache, k)
			}
		}
		if len(w.sslCache) >= 4096 {
			clear(w.sslCache)
		}
	}
	w.sslCache[key] = sslMemo{res: res, until: now.Add(60 * time.Second)}
	w.mu.Unlock()
	return res
}

func delay(s db.Settings, r checker.Result, fail int64) int64 {
	switch r.Code {
	case "":
		return int64(s.Int("check_interval_hours"))*3600 + rand.Int64N(3601)
	case "rate_limited":
		if r.RetryAfter > 0 {
			return max(60, r.RetryAfter) + rand.Int64N(31)
		}
		return 43200 // an exhausted WHOIS quota
	case "not_found", "no_expiry":
		return 86400
	}
	switch fail {
	case 1:
		return 3600
	case 2:
		return int64(min(24, max(1, s.Int("fail_retry_hours")))) * 3600
	}
	return 86400
}

func (w *Worker) save(v db.Row, key string, r checker.Result, duration time.Duration) error {
	return w.s.Tx(func(tx *sql.Tx) error {
		settings, e := db.SettingsOf(tx)
		if e != nil {
			return e
		}
		kind, table, id := "domain", "domains", v["domain_id"]
		if v["target_id"] != nil {
			kind, table, id = "ssl", "ssl_targets", v["target_id"]
		}
		columns := "expires_at,fail_count"
		if kind == "domain" {
			columns += ",manual_expires_at"
		}
		old, e := db.One(tx, "SELECT "+columns+" FROM "+table+" WHERE id=?", id)
		if e == sql.ErrNoRows {
			return nil
		}
		if e != nil {
			return e
		}
		now := time.Now().Unix()
		status := "error"
		fail := old.Int("fail_count") + 1
		var expiry any
		if r.Code == "" {
			status = "ok"
			fail = 0
			// A registry can confirm a domain without publishing an expiry.
			// Persist NULL so that a missing date never triggers expiry alerts.
			if r.Expiry != 0 {
				expiry = r.Expiry
			}
			if old["manual_expires_at"] == nil && notify.Day(r.Expiry) != notify.Day(old.Int("expires_at")) {
				if _, e = tx.Exec("DELETE FROM notifications WHERE subject_key=? AND status='pending'", key); e != nil {
					return e
				}
			}
			if kind == "domain" {
				_, e = tx.Exec("UPDATE domains SET expires_at=?,registrar=?,expiry_source=? WHERE id=?", expiry, r.Registrar, r.Source, id)
			} else {
				_, e = tx.Exec("UPDATE ssl_targets SET expires_at=?,issuer=?,cert_covers_host=?,chain_trusted=? WHERE id=?", expiry, r.Issuer, r.Covers, r.Trusted, id)
			}
			if e != nil {
				return e
			}
		}
		next := now + delay(settings, r, fail)
		if v["cached_at"] != nil {
			now = v.Int("cached_at")
			next = v.Int("cached_until")
		}
		if _, e = tx.Exec("UPDATE "+table+" SET fail_count=?,last_checked_at=?,next_check_at=?,last_error=? WHERE id=?", fail, now, next, r.Code, id); e != nil {
			return e
		}
		_, e = tx.Exec(`INSERT INTO check_logs(domain_id,target_id,kind,status,source,expires_at,error_code,duration_ms,checked_at) VALUES(?,?,?,?,?,?,?,?,?)`, v["domain_id"], v["target_id"], kind, status, r.Source, expiry, r.Code, duration.Milliseconds(), now)
		return e
	})
}

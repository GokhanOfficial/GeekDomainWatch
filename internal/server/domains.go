package server

import (
	"cmp"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/domain"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/notify"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/worker"
)

const (
	maxBulk     = 100
	maxPageSize = 100
	// Same horizons as the UI: see web/src/lib/domain-status.ts.
	soonDays       = 30
	criticalTarget = 7
)

type targetView struct {
	ID            int64  `json:"id"`
	Host          string `json:"host"`
	Port          int64  `json:"port"`
	ExpiresAt     any    `json:"expires_at"`
	RemainingDays *int   `json:"remaining_days"`
	Issuer        string `json:"issuer"`
	Covers        any    `json:"cert_covers_host"`
	Trusted       any    `json:"chain_trusted"`
	LastCheckedAt any    `json:"last_checked_at"`
	FailCount     int64  `json:"fail_count"`
	LastError     string `json:"last_error"`
}

type domainView struct {
	ManualExpiry        *string      `json:"manual_expiry"`
	ManualRegistrar     any          `json:"manual_registrar"`
	ID                  int64        `json:"id"`
	Name                string       `json:"name"`
	Registrar           string       `json:"registrar"`
	ExpiresAt           any          `json:"expires_at"`
	RemainingDays       *int         `json:"remaining_days"`
	ExpirySource        string       `json:"expiry_source"`
	LastCheckedAt       any          `json:"last_checked_at"`
	NextCheckAt         int64        `json:"next_check_at"`
	FailCount           int64        `json:"fail_count"`
	LastError           string       `json:"last_error"`
	NotifyPaused        bool         `json:"notify_paused"`
	CustomDomainDays    []int        `json:"custom_domain_days"`
	CustomSSLDays       []int        `json:"custom_ssl_days"`
	EffectiveDomainDays []int        `json:"effective_domain_days"`
	EffectiveSSLDays    []int        `json:"effective_ssl_days"`
	Notes               string       `json:"notes"`
	CreatedAt           int64        `json:"created_at"`
	Targets             []targetView `json:"ssl_targets"`
}

func remaining(v any, now int64) *int {
	expiry, ok := v.(int64)
	if !ok {
		return nil
	}
	n := notify.Remaining(expiry, now)
	return &n
}

func viewTarget(t db.Row, now int64) targetView {
	return targetView{
		ID: t.Int("id"), Host: t.String("host"), Port: t.Int("port"),
		ExpiresAt: t["expires_at"], RemainingDays: remaining(t["expires_at"], now),
		Issuer: t.String("issuer"), Covers: t["cert_covers_host"], Trusted: t["chain_trusted"],
		LastCheckedAt: t["last_checked_at"], FailCount: t.Int("fail_count"), LastError: t.String("last_error"),
	}
}

func profileZone(profile db.Row) *time.Location {
	loc, err := time.LoadLocation(profile.String("timezone"))
	if err != nil {
		return time.UTC
	}
	return loc
}

func viewDomain(d db.Row, targets []db.Row, profile db.Row, now int64) domainView {
	v := domainView{
		ID: d.Int("id"), Name: d.String("name"), Registrar: d.String("registrar"),
		ExpiresAt: d["expires_at"], RemainingDays: remaining(d["expires_at"], now),
		ExpirySource: d.String("expiry_source"), LastCheckedAt: d["last_checked_at"], NextCheckAt: d.Int("next_check_at"),
		FailCount: d.Int("fail_count"), LastError: d.String("last_error"), NotifyPaused: d.Bool("notify_paused"),
		CustomDomainDays: d.Days("custom_domain_days"), CustomSSLDays: d.Days("custom_ssl_days"),
		Notes: d.String("notes"), CreatedAt: d.Int("created_at"), Targets: []targetView{},
	}
	if stamp, ok := d["manual_expires_at"].(int64); ok {
		date := time.Unix(stamp, 0).In(profileZone(profile)).Format(time.DateOnly)
		v.ManualExpiry = &date
		v.ExpiresAt, v.RemainingDays, v.ExpirySource = stamp, remaining(stamp, now), "manual"
	}
	if name, ok := d["manual_registrar"].(string); ok {
		v.ManualRegistrar, v.Registrar = name, name
	}
	// Zero marks a queued check, which is due now.
	if v.NextCheckAt == 0 {
		v.NextCheckAt = now
	}
	if v.EffectiveDomainDays = v.CustomDomainDays; v.EffectiveDomainDays == nil {
		v.EffectiveDomainDays = profile.Days("default_domain_days")
	}
	if v.EffectiveSSLDays = v.CustomSSLDays; v.EffectiveSSLDays == nil {
		v.EffectiveSSLDays = profile.Days("default_ssl_days")
	}
	for _, t := range targets {
		v.Targets = append(v.Targets, viewTarget(t, now))
	}
	return v
}

func within(days *int, from, to int) bool { return days != nil && *days >= from && *days <= to }

func (v domainView) expired() bool {
	return within(v.RemainingDays, 0, 0) || slices.ContainsFunc(v.Targets, func(t targetView) bool { return within(t.RemainingDays, 0, 0) })
}

func (v domainView) expiring() bool {
	return !v.expired() && (within(v.RemainingDays, 1, soonDays) || slices.ContainsFunc(v.Targets, func(t targetView) bool { return within(t.RemainingDays, 1, soonDays) }))
}

func (v domainView) sslIssue() bool {
	return slices.ContainsFunc(v.Targets, func(t targetView) bool {
		return within(t.RemainingDays, 0, criticalTarget) || t.Covers == false || t.Trusted == false || t.LastError != ""
	})
}

func (v domainView) hasError() bool {
	return v.LastError != "" || slices.ContainsFunc(v.Targets, func(t targetView) bool { return t.LastError != "" })
}

func (v domainView) matches(needle string) bool {
	texts := []string{v.Name, v.Registrar, v.Notes}
	for _, t := range v.Targets {
		texts = append(texts, t.Host)
	}
	return slices.ContainsFunc(texts, func(s string) bool { return strings.Contains(strings.ToLower(s), needle) })
}

// domains reads every domain of one user. The list is bounded by the quota.
func (a *api) domains(c *caller) ([]domainView, error) {
	rows, e := db.Rows(a.Store, "SELECT * FROM domains WHERE user_id=?", c.id)
	if e != nil {
		return nil, e
	}
	targets, e := db.Rows(a.Store, "SELECT t.* FROM ssl_targets t JOIN domains d ON d.id=t.domain_id WHERE d.user_id=? ORDER BY t.id", c.id)
	if e != nil {
		return nil, e
	}
	byDomain := map[int64][]db.Row{}
	for _, t := range targets {
		byDomain[t.Int("domain_id")] = append(byDomain[t.Int("domain_id")], t)
	}
	now := time.Now().Unix()
	views := []domainView{}
	for _, d := range rows {
		views = append(views, viewDomain(d, byDomain[d.Int("id")], c.profile, now))
	}
	return views, nil
}

func (a *api) domain(c *caller, id int64) (domainView, error) {
	d, e := a.Store.Domain(c.id, id)
	if e != nil {
		return domainView{}, e
	}
	targets, _ := d["ssl_targets"].([]db.Row)
	return viewDomain(d, targets, c.profile, time.Now().Unix()), nil
}

func (a *api) domainRoutes(mux *http.ServeMux) {
	a.route(mux, "GET /api/v1/domains", a.listDomains)
	a.route(mux, "POST /api/v1/domains", a.createDomain)
	a.route(mux, "POST /api/v1/domains/bulk", a.createDomains)
	a.route(mux, "GET /api/v1/domains/{id}", a.getDomain)
	a.route(mux, "PATCH /api/v1/domains/{id}", a.updateDomain)
	a.route(mux, "DELETE /api/v1/domains/{id}", a.deleteDomain)
	a.route(mux, "POST /api/v1/domains/{id}/check", a.checkDomain)
	a.route(mux, "POST /api/v1/domains/{id}/targets", a.addTarget)
	a.route(mux, "DELETE /api/v1/domains/{id}/targets/{targetId}", a.deleteTarget)
	a.route(mux, "GET /api/v1/domains/{id}/logs", a.domainLogs)
}

// paging reads page and page_size. ok is false after an error was written.
func paging(w http.ResponseWriter, r *http.Request) (page, size int, ok bool) {
	q := r.URL.Query()
	page, size = 1, 25
	var e error
	if v := q.Get("page"); v != "" {
		if page, e = strconv.Atoi(v); e != nil || page < 1 || page > 1_000_000 {
			invalid(w, "Invalid page")
			return 0, 0, false
		}
	}
	if v := q.Get("page_size"); v != "" {
		if size, e = strconv.Atoi(v); e != nil || size < 1 || size > maxPageSize {
			invalid(w, "Invalid page size")
			return 0, 0, false
		}
	}
	return page, size, true
}

func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, e := strconv.ParseInt(r.PathValue(name), 10, 64)
	if e != nil || id <= 0 {
		notFound(w)
		return 0, false
	}
	return id, true
}

func (a *api) listDomains(w http.ResponseWriter, r *http.Request, c *caller) {
	page, size, ok := paging(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	status, order := q.Get("status"), q.Get("sort")
	filters := map[string]func(domainView) bool{
		"": nil, "all": nil,
		"expiring": domainView.expiring,
		"expired":  domainView.expired,
		"error":    domainView.hasError,
		"paused":   func(v domainView) bool { return v.NotifyPaused },
	}
	filter, known := filters[status]
	if !known || order != "" && order != "expiry" && order != "name" && order != "created" {
		invalid(w, "Invalid status or sort")
		return
	}
	all, e := a.domains(c)
	if e != nil {
		storeError(w, r, e)
		return
	}
	summary := map[string]int{"total_domains": len(all), "expiring_soon": 0, "expired": 0, "ssl_issues": 0, "errors": 0}
	needle := strings.ToLower(strings.TrimSpace(q.Get("q")))
	items := []domainView{}
	for _, v := range all {
		for key, match := range map[string]bool{"expiring_soon": v.expiring(), "expired": v.expired(), "ssl_issues": v.sslIssue(), "errors": v.hasError()} {
			if match {
				summary[key]++
			}
		}
		if (filter == nil || filter(v)) && (needle == "" || v.matches(needle)) {
			items = append(items, v)
		}
	}
	slices.SortFunc(items, func(x, y domainView) int {
		byName := cmp.Compare(x.Name, y.Name)
		switch order {
		case "name":
			return byName
		case "created":
			return cmp.Or(cmp.Compare(y.CreatedAt, x.CreatedAt), cmp.Compare(y.ID, x.ID))
		}
		// Soonest expiry first; domains without a date go last.
		a, b := x.ExpiresAt, y.ExpiresAt
		if a == nil || b == nil {
			if a == nil && b == nil {
				return byName
			}
			if a == nil {
				return 1
			}
			return -1
		}
		return cmp.Or(cmp.Compare(a.(int64), b.(int64)), byName)
	})
	total := len(items)
	start := min((page-1)*size, total)
	reply(w, 200, map[string]any{"items": items[start:min(start+size, total)], "page": page, "page_size": size, "total": total, "summary": summary})
}

func (a *api) createDomain(w http.ResponseWriter, r *http.Request, c *caller) {
	var in struct {
		Input      string `json:"input"`
		MonitorSSL bool   `json:"monitor_ssl"`
		Port       *int   `json:"ssl_port"`
		Notes      string `json:"notes"`
	}
	if !decode(w, r, &in) || a.limited(w, r, c, "add", 30, 60) {
		return
	}
	port := 443
	if in.Port != nil {
		port = *in.Port
	}
	id, e := a.Store.Add(c.id, in.Input, in.MonitorSSL, port, in.Notes)
	if e != nil {
		storeError(w, r, e)
		return
	}
	a.Pool.Wake()
	v, e := a.domain(c, id)
	if e != nil {
		storeError(w, r, e)
		return
	}
	reply(w, 201, v)
}

type bulkResult struct {
	Input  string `json:"input"`
	Status string `json:"status"`
	ID     int64  `json:"domain_id,omitempty"`
	Name   string `json:"name,omitempty"`
	Error  string `json:"error,omitempty"`
}

func (a *api) createDomains(w http.ResponseWriter, r *http.Request, c *caller) {
	var in struct {
		Inputs     []string `json:"inputs"`
		MonitorSSL bool     `json:"monitor_ssl"`
		Port       *int     `json:"ssl_port"`
	}
	if !decode(w, r, &in) {
		return
	}
	port := 443
	if in.Port != nil {
		port = *in.Port
	}
	if len(in.Inputs) == 0 || len(in.Inputs) > maxBulk || in.MonitorSSL && (port < 1 || port > 65535) {
		invalid(w, "Between 1 and 100 domains and a valid port are required")
		return
	}
	if a.limited(w, r, c, "bulk", 5, 60) {
		return
	}
	if wait := a.limits.WaitN("add:user:"+c.id, len(in.Inputs), 100, seconds(60)); wait > 0 {
		rateLimited(w, wait)
		return
	}
	results := []bulkResult{}
	added := false
	for _, input := range in.Inputs {
		item := bulkResult{Input: input, Status: "error"}
		id, e := a.Store.Add(c.id, input, in.MonitorSSL, port, "")
		switch {
		case e == nil:
			name, _, _ := domain.ParseInput(input)
			item.Status, item.ID, item.Name, added = "added", id, name, true
		case errors.Is(e, db.ErrDuplicate):
			item.Status, item.Error = "skipped", "duplicate"
		case errors.Is(e, db.ErrLimit):
			item.Error = "quota_exceeded"
		case errors.Is(e, db.ErrInput):
			item.Error = "invalid_input"
		default:
			item.Error = "other"
		}
		results = append(results, item)
	}
	if added {
		a.Pool.Wake()
	}
	reply(w, 200, map[string]any{"results": results})
}

const notificationSelect = `SELECT n.id,n.domain_id,d.name domain_name,n.target_id,t.host target_host,t.port target_port,n.kind,n.channel,n.threshold_days,n.expires_at,n.status,n.attempts,n.last_error,n.created_at,n.sent_at
 FROM notifications n JOIN domains d ON d.id=n.domain_id LEFT JOIN ssl_targets t ON t.id=n.target_id`

func (a *api) logs(id int64, limit int) ([]db.Row, error) {
	return db.Rows(a.Store, "SELECT id,target_id,kind,status,source,expires_at,error_code,duration_ms,checked_at FROM check_logs WHERE domain_id=? ORDER BY checked_at DESC,id DESC LIMIT ?", id, limit)
}

func (a *api) getDomain(w http.ResponseWriter, r *http.Request, c *caller) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	v, e := a.domain(c, id)
	if e != nil {
		storeError(w, r, e)
		return
	}
	logs, e := a.logs(id, 20)
	if e != nil {
		storeError(w, r, e)
		return
	}
	history, e := db.Rows(a.Store, notificationSelect+" WHERE n.user_id=? AND n.domain_id=? ORDER BY n.created_at DESC,n.id DESC LIMIT 20", c.id, id)
	if e != nil {
		storeError(w, r, e)
		return
	}
	reply(w, 200, struct {
		domainView
		Logs          []db.Row `json:"check_logs"`
		Notifications []db.Row `json:"notifications"`
	}{v, logs, history})
}

func (a *api) updateDomain(w http.ResponseWriter, r *http.Request, c *caller) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		ManualExpiry    opt[string] `json:"manual_expiry"`
		ManualRegistrar opt[string] `json:"manual_registrar"`
		Paused          opt[bool]   `json:"notify_paused"`
		DomainDays      opt[[]int]  `json:"custom_domain_days"`
		SSLDays         opt[[]int]  `json:"custom_ssl_days"`
		Notes           opt[string] `json:"notes"`
	}
	if !decode(w, r, &in) {
		return
	}
	current, e := a.domain(c, id)
	if e != nil {
		storeError(w, r, e)
		return
	}
	// Validate everything before the first write, so a bad field changes nothing.
	if in.Paused.Null || in.Notes.Null || utf8.RuneCountInString(in.Notes.V) > 500 {
		invalid(w, "Invalid notes or pause flag")
		return
	}
	var expiry, registrar any
	if in.ManualExpiry.Set && !in.ManualExpiry.Null {
		date, err := time.ParseInLocation(time.DateOnly, in.ManualExpiry.V, profileZone(c.profile))
		if err != nil || date.Year() < 1970 || date.Format(time.DateOnly) != in.ManualExpiry.V {
			invalid(w, "Invalid expiry date")
			return
		}
		// Calendar day in the account's timezone, including DST transitions.
		expiry = date.AddDate(0, 0, 1).Add(-time.Second).Unix()
	}
	if in.ManualRegistrar.Set && !in.ManualRegistrar.Null {
		name := strings.TrimSpace(in.ManualRegistrar.V)
		if name == "" || utf8.RuneCountInString(name) > 200 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			invalid(w, "Invalid registrar")
			return
		}
		registrar = name
	}
	days := map[string]opt[[]int]{"domain": in.DomainDays, "ssl": in.SSLDays}
	for _, v := range days {
		if v.Set && !v.Null {
			if _, e := domain.Days(v.V); e != nil {
				invalid(w, "Use 1 to 12 different days between 1 and 365")
				return
			}
		}
	}
	for kind, v := range days {
		if !v.Set {
			continue
		}
		var value []int // nil inherits the user default
		if !v.Null {
			value = v.V
		}
		if e = a.Store.SetDays(c.id, id, kind, value); e != nil {
			storeError(w, r, e)
			return
		}
	}
	if in.ManualExpiry.Set || in.ManualRegistrar.Set {
		e = a.Store.Tx(func(tx *sql.Tx) error {
			if in.ManualExpiry.Set {
				if _, err := tx.Exec("UPDATE domains SET manual_expires_at=? WHERE id=? AND user_id=?", expiry, id, c.id); err != nil {
					return err
				}
				// Changing the effective date invalidates only pending domain reminders.
				if _, err := tx.Exec(`DELETE FROM notifications WHERE domain_id=? AND user_id=? AND kind='domain' AND status='pending'
					AND expires_at IS NOT (SELECT coalesce(manual_expires_at,expires_at) FROM domains WHERE id=? AND user_id=?)`, id, c.id, id, c.id); err != nil {
					return err
				}
			}
			if in.ManualRegistrar.Set {
				_, err := tx.Exec("UPDATE domains SET manual_registrar=? WHERE id=? AND user_id=?", registrar, id, c.id)
				return err
			}
			return nil
		})
		if e != nil {
			storeError(w, r, e)
			return
		}
	}
	paused, notes := current.NotifyPaused, current.Notes
	if in.Paused.Set {
		paused = in.Paused.V
	}
	if in.Notes.Set {
		notes = in.Notes.V
	}
	if in.Paused.Set || in.Notes.Set {
		if _, e = a.Store.Exec("UPDATE domains SET notify_paused=?,notes=? WHERE id=? AND user_id=?", paused, notes, id, c.id); e != nil {
			storeError(w, r, e)
			return
		}
	}
	v, e := a.domain(c, id)
	if e != nil {
		storeError(w, r, e)
		return
	}
	reply(w, 200, v)
}

func (a *api) deleteDomain(w http.ResponseWriter, r *http.Request, c *caller) {
	id, ok := pathID(w, r, "id")
	if !ok || a.limited(w, r, c, "delete", 30, 60) {
		return
	}
	if e := a.Store.DeleteDomain(c.id, id); e != nil {
		storeError(w, r, e)
		return
	}
	noContent(w)
}

func (a *api) checkDomain(w http.ResponseWriter, r *http.Request, c *caller) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	e := a.Pool.Queue(c.id, id, 0)
	var wait worker.CooldownError
	if errors.As(e, &wait) {
		rateLimited(w, wait.RetryAfter)
		return
	}
	if e != nil {
		storeError(w, r, e)
		return
	}
	reply(w, 202, map[string]any{"status": "queued"})
}

func (a *api) addTarget(w http.ResponseWriter, r *http.Request, c *caller) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Host string `json:"host"`
		Port *int   `json:"port"`
	}
	if !decode(w, r, &in) || a.limited(w, r, c, "add", 30, 60) {
		return
	}
	port := 443
	if in.Port != nil {
		port = *in.Port
	}
	target, e := a.Store.AddTarget(c.id, id, in.Host, port)
	if e != nil {
		storeError(w, r, e)
		return
	}
	a.Pool.Wake()
	row, e := db.One(a.Store, "SELECT * FROM ssl_targets WHERE id=?", target)
	if e != nil {
		storeError(w, r, e)
		return
	}
	reply(w, 201, viewTarget(row, time.Now().Unix()))
}

func (a *api) deleteTarget(w http.ResponseWriter, r *http.Request, c *caller) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	target, ok := pathID(w, r, "targetId")
	if !ok || a.limited(w, r, c, "delete", 30, 60) {
		return
	}
	if e := a.Store.DeleteTarget(c.id, id, target); e != nil {
		storeError(w, r, e)
		return
	}
	noContent(w)
}

func (a *api) domainLogs(w http.ResponseWriter, r *http.Request, c *caller) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if _, e := a.Store.Domain(c.id, id); e != nil {
		storeError(w, r, e)
		return
	}
	logs, e := a.logs(id, 100)
	if e != nil {
		storeError(w, r, e)
		return
	}
	reply(w, 200, map[string]any{"items": logs})
}

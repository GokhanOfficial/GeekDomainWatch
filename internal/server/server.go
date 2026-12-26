// Package server is the HTTP surface described in docs/FRONTEND_API_CONTRACT.md.
package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/auth"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/config"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/email"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/kratos"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/telegram"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/webui"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/worker"
)

const maxBody = 1 << 20

type Deps struct {
	Store  *db.Store
	Config config.Config
	Kratos *kratos.Client
	Bot    *telegram.BotManager
	Mail   email.EmailSender
	Pool   *worker.Worker
}

type api struct {
	Deps
	limits auth.Limiter
}

// New serves the API and the embedded UI. Browser reads never contact a registry
// or change the persisted schedule.
func New(d Deps) http.Handler {
	a := &api{Deps: d}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /livez", func(w http.ResponseWriter, r *http.Request) { reply(w, 200, map[string]any{"status": "ok"}) })
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if !a.Store.Healthy(a.Config.MaxAge) {
			fail(w, 503, "unhealthy", "Worker or database unavailable")
			return
		}
		reply(w, 200, map[string]any{"status": "ok", "worker_age_secs": a.Store.Age("worker_heartbeat")})
	})
	v1 := http.NewServeMux()
	a.profileRoutes(v1)
	a.domainRoutes(v1)
	a.settingsRoutes(v1)
	a.adminRoutes(v1)
	v1.HandleFunc("/api/v1/", func(w http.ResponseWriter, r *http.Request) { notFound(w) })
	// Every /api/v1/ request (including unknown paths and wrong methods) goes through auth first.
	mux.Handle("/api/v1/", a.withAuth(v1))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { notFound(w) })
	mux.Handle("/", webui.Handler())
	handler := withGzip(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; img-src 'self' data:")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		handler.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func noContent(w http.ResponseWriter) { w.WriteHeader(204) }

func fail(w http.ResponseWriter, status int, code, message string) {
	reply(w, status, map[string]any{"error": code, "message": message, "details": map[string]any{}})
}

func notFound(w http.ResponseWriter) { fail(w, 404, "not_found", "Not found") }

func invalid(w http.ResponseWriter, message string) { fail(w, 400, "invalid_input", message) }

func rateLimited(w http.ResponseWriter, wait int) {
	w.Header().Set("Retry-After", strconv.Itoa(wait))
	reply(w, 429, map[string]any{"error": "rate_limited", "message": "Too many requests, try again later", "details": map[string]any{"retry_after_secs": wait}})
}

// storeError maps repository errors. Unexpected ones are logged and hidden.
func storeError(w http.ResponseWriter, r *http.Request, e error) {
	switch {
	case errors.Is(e, sql.ErrNoRows):
		notFound(w)
	case errors.Is(e, db.ErrInput):
		invalid(w, "Invalid domain, host, port or notes")
	case errors.Is(e, db.ErrDuplicate):
		fail(w, 409, "duplicate", "Already monitored")
	case errors.Is(e, db.ErrLimit):
		fail(w, 409, "quota_exceeded", "Limit reached")
	default:
		slog.Error("request failed", "route", r.Pattern, "error", e.Error())
		fail(w, 500, "internal", "Internal error")
	}
}

// decode reads exactly one JSON value without unknown fields.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(&struct{}{}) != io.EOF {
		invalid(w, "Invalid request body")
		return false
	}
	return true
}

// opt tells an absent field apart from an explicit null.
type opt[T any] struct {
	Set, Null bool
	V         T
}

func (o *opt[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Null = true
		return nil
	}
	return json.Unmarshal(b, &o.V)
}

// limited applies a per-user budget and a wider per-address one.
func (a *api) limited(w http.ResponseWriter, r *http.Request, c *caller, name string, limit int, window int) bool {
	d := seconds(window)
	wait := a.limits.Wait(name+":user:"+c.id, limit, d)
	if wait == 0 {
		wait = a.limits.Wait(name+":ip:"+auth.IP(r, a.Config.Proxies), 5*limit, d)
	}
	if wait > 0 {
		rateLimited(w, wait)
		return true
	}
	return false
}

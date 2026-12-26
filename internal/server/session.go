package server

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/auth"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/email"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/kratos"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/telegram"
)

type callerKey struct{}

// caller is the authenticated request: the Kratos session plus the local profile.
type caller struct {
	id      string
	session kratos.Session
	profile db.Row
	admin   bool
}

type handler func(http.ResponseWriter, *http.Request, *caller)

func seconds(n int) time.Duration { return time.Duration(n) * time.Second }

// withAuth enforces session, account status and CSRF checks across the entire /api/v1/ prefix.
func (a *api) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, e := auth.RequireAuth(r, a.Kratos)
		if e != nil {
			status, code, login := auth.Challenge(e, a.Config.Login, a.Config.Public)
			body := map[string]any{"error": code, "message": "Authentication required", "details": map[string]any{}}
			if status == 503 {
				body["message"] = "Authentication service unavailable"
			}
			if login != "" {
				body["login_url"] = login
			}
			reply(w, status, body)
			return
		}
		who := session.Identity
		profile, e := db.Profile(a.Store, who.ID)
		needSync := e != nil ||
			profile.String("kratos_email") != who.Traits.Email ||
			profile.Bool("kratos_email_verified") != who.Verified() ||
			profile.String("display_name") != who.Display() ||
			time.Now().Unix()-profile.Int("last_seen_at") >= 60
		if needSync {
			if e = a.Store.User(who.ID, who.Traits.Email, who.Verified(), who.Display()); e != nil {
				storeError(w, r, e)
				return
			}
			profile, e = db.Profile(a.Store, who.ID)
			if e != nil {
				storeError(w, r, e)
				return
			}
		}
		c := &caller{id: who.ID, session: session, profile: profile, admin: who.Admin(a.Config.Role, a.Config.Emails)}
		if profile["disabled_at"] != nil && !c.admin {
			fail(w, 403, "account_disabled", "This account is suspended")
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" && !auth.Valid(r, a.Config.CSRF, session.ID, a.Config.Public) {
			fail(w, 403, "csrf_invalid", "Security token is missing or expired")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), callerKey{}, c)))
	})
}

func (a *api) route(mux *http.ServeMux, pattern string, next handler) {
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		c, _ := r.Context().Value(callerKey{}).(*caller)
		if c == nil {
			fail(w, 401, "unauthorized", "Authentication required")
			return
		}
		next(w, r, c)
	})
}

func (a *api) adminRoute(mux *http.ServeMux, pattern string, next handler) {
	a.route(mux, pattern, func(w http.ResponseWriter, r *http.Request, c *caller) {
		if auth.RequireAdmin(c.admin) != nil {
			fail(w, 403, "forbidden", "Administrator access required")
			return
		}
		next(w, r, c)
	})
}

func (a *api) profileRoutes(mux *http.ServeMux) {
	a.route(mux, "GET /api/v1/me", a.me)
	a.route(mux, "PATCH /api/v1/me/preferences", a.preferences)
	a.route(mux, "POST /api/v1/auth/logout", a.logout)
	a.route(mux, "DELETE /api/v1/me/data", a.deleteData)
}

func (a *api) me(w http.ResponseWriter, r *http.Request, c *caller) {
	s, e := db.SettingsOf(a.Store)
	if e != nil {
		storeError(w, r, e)
		return
	}
	p := c.profile
	reply(w, 200, map[string]any{
		"kratos_id":               c.id,
		"kratos_email":            p.String("kratos_email"),
		"kratos_email_verified":   p.Bool("kratos_email_verified"),
		"display_name":            p.String("display_name"),
		"timezone":                p.String("timezone"),
		"locale":                  p.String("locale"),
		"is_admin":                c.admin,
		"csrf_token":              auth.Token(a.Config.CSRF, c.session.ID),
		"auth_urls":               map[string]any{"login_url": a.Config.Login, "settings_url": a.Config.Settings},
		"domain_count":            p.Int("domain_count"),
		"domain_limit":            p.Int("domain_limit"),
		"target_limit":            p.Int("target_limit"),
		"telegram_bot_configured": telegram.Configured(s),
		"telegram_bot_username":   strings.TrimPrefix(s["telegram_bot_username"], "@"),
		"smtp_configured":         email.Configured(s),
	})
}

func (a *api) preferences(w http.ResponseWriter, r *http.Request, c *caller) {
	var in struct {
		Timezone opt[string] `json:"timezone"`
		Locale   opt[string] `json:"locale"`
	}
	if !decode(w, r, &in) {
		return
	}
	zone, locale := c.profile.String("timezone"), c.profile.String("locale")
	if in.Timezone.Set {
		zone = in.Timezone.V
		// LoadLocation maps "" to UTC and "Local" to the server's own zone.
		if _, e := time.LoadLocation(zone); e != nil || zone == "" || zone == "Local" || utf8.RuneCountInString(zone) > 64 {
			invalid(w, "Unknown time zone")
			return
		}
	}
	if in.Locale.Set {
		locale = in.Locale.V
		if locale != "tr" && locale != "en" {
			invalid(w, "Unsupported language")
			return
		}
	}
	if _, e := a.Store.Exec("UPDATE users SET timezone=?,locale=? WHERE kratos_id=?", zone, locale, c.id); e != nil {
		storeError(w, r, e)
		return
	}
	reply(w, 200, map[string]any{"timezone": zone, "locale": locale})
}

func (a *api) logout(w http.ResponseWriter, r *http.Request, c *caller) {
	target := a.Config.KratosPublic + "/self-service/logout/browser"
	pub, pubErr := url.Parse(a.Config.KratosPublic)
	if cookie, e := r.Cookie(kratos.Cookie); e == nil {
		if link, e := a.Kratos.LogoutURL(r.Context(), cookie.Value); e == nil && pubErr == nil {
			if u, e := url.Parse(link); e == nil && u.User == nil && strings.EqualFold(u.Scheme, pub.Scheme) && strings.EqualFold(u.Host, pub.Host) {
				target = link
			}
		}
	}
	a.Kratos.Invalidate(c.session.ID)
	reply(w, 200, map[string]any{"logout_url": target})
}

func (a *api) deleteData(w http.ResponseWriter, r *http.Request, c *caller) {
	var in struct {
		Confirm string `json:"confirm"`
	}
	if !decode(w, r, &in) || a.limited(w, r, c, "delete", 10, 60) {
		return
	}
	if in.Confirm != "DELETE" {
		invalid(w, "Confirmation is required")
		return
	}
	if e := a.Store.ClearUserData(c.id, c.admin); e != nil {
		if errors.Is(e, db.ErrDisabled) {
			fail(w, 403, "account_disabled", "This account is suspended")
			return
		}
		storeError(w, r, e)
		return
	}
	noContent(w)
}

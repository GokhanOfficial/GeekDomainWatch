package kratos

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/crypto"
	"golang.org/x/sync/singleflight"
)

const Cookie = "ory_kratos_session"

var (
	Unauthorized = errors.New("unauthorized")
	Unavailable  = errors.New("auth_unavailable")
	AAL2         = errors.New("aal2_required")
)

type Address struct {
	Value, Via string
	Verified   bool
}

type Identity struct {
	ID       string
	State    string
	Metadata struct{ Role string } `json:"metadata_public"`
	Traits   struct {
		Email   string
		Name    any
		Display string `json:"display_name"`
	}
	Addresses []Address `json:"verifiable_addresses"`
}

func (i Identity) verify(email string) bool {
	for _, a := range i.Addresses {
		if a.Verified && a.Via == "email" && email != "" && strings.EqualFold(a.Value, email) {
			return true
		}
	}
	return false
}

func (i Identity) Verified() bool { return i.verify(i.Traits.Email) }

func (i Identity) Admin(role string, emails []string) bool {
	if role != "" && i.Metadata.Role == role {
		return true
	}
	for _, e := range emails {
		if i.verify(e) {
			return true
		}
	}
	return false
}

func (i Identity) Display() string {
	if i.Traits.Display != "" {
		return i.Traits.Display
	}
	switch n := i.Traits.Name.(type) {
	case string:
		return n
	case map[string]any:
		f, _ := n["first"].(string)
		l, _ := n["last"].(string)
		return strings.TrimSpace(f + " " + l)
	}
	return ""
}

type Session struct {
	ID       string
	Active   bool
	Identity Identity
	Expires  time.Time `json:"expires_at"`
}

type entry struct {
	s     Session
	until time.Time
}

type Client struct {
	base    string
	http    *http.Client
	mu      sync.Mutex
	cache   map[string]entry
	revoked map[string]time.Time
	group   singleflight.Group
	clean   time.Time
}

func New(base string) *Client {
	return &Client{base: base, http: &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, cache: map[string]entry{}, revoked: map[string]time.Time{}}
}

func (c *Client) Invalidate(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.revoked[id] = time.Now().Add(20 * time.Second)
	for k, v := range c.cache {
		if v.s.ID == id {
			delete(c.cache, k)
		}
	}
}

func (c *Client) Validate(ctx context.Context, cookie string) (Session, error) {
	if cookie == "" || (&http.Cookie{Name: Cookie, Value: cookie}).Valid() != nil {
		return Session{}, Unauthorized
	}
	k := crypto.Hash(cookie)
	ch := c.group.DoChan(k, func() (any, error) {
		c.mu.Lock()
		now := time.Now()
		if now.After(c.clean) {
			for key, v := range c.cache {
				if !v.until.After(now) {
					delete(c.cache, key)
				}
			}
			for id, v := range c.revoked {
				if !v.After(now) {
					delete(c.revoked, id)
				}
			}
			c.clean = now.Add(20 * time.Second)
		}
		v, ok := c.cache[k]
		c.mu.Unlock()
		if ok && now.Before(v.until) {
			return v.s, nil
		}
		s, e := c.fetch(context.WithoutCancel(ctx), cookie)
		if e != nil {
			return nil, e
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if time.Now().Before(c.revoked[s.ID]) {
			return nil, Unauthorized
		}
		until := time.Now().Add(20 * time.Second)
		if !s.Expires.IsZero() && s.Expires.Before(until) {
			until = s.Expires
		}
		c.cache[k] = entry{s, until}
		return s, nil
	})
	select {
	case <-ctx.Done():
		return Session{}, Unavailable
	case res := <-ch:
		if res.Err != nil {
			return Session{}, res.Err
		}
		s := res.Val.(Session)
		c.mu.Lock()
		defer c.mu.Unlock()
		if time.Now().Before(c.revoked[s.ID]) {
			return Session{}, Unauthorized
		}
		return s, nil
	}
}

func (c *Client) fetch(ctx context.Context, cookie string) (Session, error) {
	var s Session
	r, e := http.NewRequestWithContext(ctx, "GET", c.base+"/sessions/whoami", nil)
	if e != nil {
		return s, Unavailable
	}
	r.AddCookie(&http.Cookie{Name: Cookie, Value: cookie})
	r.Header.Set("Accept", "application/json")
	resp, e := c.http.Do(r)
	if e != nil {
		return s, Unavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 {
		return s, Unauthorized
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if e != nil {
		return s, Unavailable
	}
	if resp.StatusCode == 403 {
		var v struct{ Error struct{ ID string } }
		if json.Unmarshal(b, &v) == nil && v.Error.ID == "session_aal2_required" {
			return s, AAL2
		}
		return s, Unauthorized
	}
	if resp.StatusCode != 200 || json.Unmarshal(b, &s) != nil || s.ID == "" || s.Identity.ID == "" {
		return Session{}, Unavailable
	}
	if s.Identity.State != "" && s.Identity.State != "active" {
		return Session{}, Unauthorized
	}
	if !s.Active || !s.Expires.IsZero() && !time.Now().Before(s.Expires) {
		return Session{}, Unauthorized
	}
	return s, nil
}

// LogoutURL asks Kratos for the one-time browser logout link of this session.
func (c *Client) LogoutURL(ctx context.Context, cookie string) (string, error) {
	r, e := http.NewRequestWithContext(ctx, "GET", c.base+"/self-service/logout/browser", nil)
	if e != nil {
		return "", Unavailable
	}
	r.AddCookie(&http.Cookie{Name: Cookie, Value: cookie})
	r.Header.Set("Accept", "application/json")
	resp, e := c.http.Do(r)
	if e != nil {
		return "", Unavailable
	}
	defer resp.Body.Close()
	var v struct {
		URL string `json:"logout_url"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&v) != nil {
		return "", Unavailable
	}
	u, e := url.Parse(v.URL)
	if e != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
		return "", Unavailable
	}
	return v.URL, nil
}

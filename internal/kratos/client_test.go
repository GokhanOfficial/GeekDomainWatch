package kratos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSession(t *testing.T) {
	var n atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		if r.Header.Get("Cookie") != "ory_kratos_session=abc" || r.URL.Path != "/sessions/whoami" || r.Header.Get("Accept") != "application/json" {
			t.Error("wrong request")
		}
		time.Sleep(10 * time.Millisecond)
		fmt.Fprint(w, `{"id":"s","active":true,"identity":{"id":"u","traits":{"email":"a@example.com"}}}`)
	}))
	defer s.Close()
	c := New(s.URL)
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, e := c.Validate(context.Background(), "abc")
			if e != nil || v.Identity.ID != "u" || v.Identity.Admin("admin", []string{"a@example.com"}) {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	c.Validate(context.Background(), "abc")
	c.Invalidate("s")
	_, e := c.Validate(context.Background(), "abc")
	if !errors.Is(e, Unauthorized) || n.Load() != 2 {
		t.Fatal(e, n.Load())
	}
}

func TestFailClosed(t *testing.T) {
	for code, want := range map[int]error{200: Unavailable, 401: Unauthorized, 403: AAL2, 500: Unavailable, 302: Unavailable} {
		n := 0
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n++
			w.Header().Set("Location", "/")
			w.WriteHeader(code)
			fmt.Fprint(w, `{"error":{"id":"session_aal2_required"}}`)
		}))
		c := New(s.URL)
		for range 2 {
			if _, e := c.Validate(context.Background(), "abc"); !errors.Is(e, want) {
				t.Fatal(code, e)
			}
		}
		s.Close()
		if n != 2 {
			t.Fatal(n)
		}
	}
}

func TestAdmin(t *testing.T) {
	var i Identity
	i.Metadata.Role = "operator"
	if !i.Admin("operator", nil) || i.Admin("admin", nil) {
		t.Fatal("role")
	}
	i.Addresses = []Address{{Value: "A@example.com", Verified: true, Via: "email"}}
	if !i.Admin("admin", []string{"a@example.com"}) || i.Verified() {
		t.Fatal("verified fallback")
	}
}

func TestRejectInvalidCookieBeforeForwarding(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{"id":"s","active":true,"identity":{"id":"a"}}`)
	}))
	defer srv.Close()
	c := New(srv.URL)
	for _, cookie := range []string{"abc;def", "abc\r\n", "abc\x00"} {
		if _, e := c.Validate(context.Background(), cookie); !errors.Is(e, Unauthorized) {
			t.Error("invalid cookie accepted")
		}
	}
	if calls.Load() != 0 {
		t.Fatal("invalid input forwarded")
	}
}

func TestStateAndLogoutURL(t *testing.T) {
	var state, link atomic.Value
	state.Store("active")
	link.Store("https://id.example.com/logout?token=x")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/self-service/logout/browser" {
			if _, e := r.Cookie(Cookie); e != nil {
				w.WriteHeader(401)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"logout_url": link.Load()})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"id": "s", "active": true, "identity": map[string]any{"id": "u", "state": state.Load()}})
	}))
	defer srv.Close()
	c := New(srv.URL)
	for i, v := range []struct {
		state string
		ok    bool
	}{{"active", true}, {"", true}, {"inactive", false}} {
		state.Store(v.state)
		_, e := c.Validate(context.Background(), "cookie"+strconv.Itoa(i))
		if v.ok && e != nil || !v.ok && !errors.Is(e, Unauthorized) {
			t.Fatal(v.state, e)
		}
	}
	got, e := c.LogoutURL(context.Background(), "cookie")
	if e != nil || got != link.Load() {
		t.Fatal(got, e)
	}
	for _, bad := range []string{"javascript:alert(1)", "/relative", "ftp://example.com/x", ""} {
		link.Store(bad)
		if _, e := c.LogoutURL(context.Background(), "cookie"); e == nil {
			t.Fatal(bad)
		}
	}
}

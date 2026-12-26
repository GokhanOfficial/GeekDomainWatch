package server

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/auth"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/checker"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/config"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/email"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/kratos"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/telegram"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/worker"
)

const origin = "https://watch.example.com"

var (
	goodToken    = "123456:" + strings.Repeat("g", 30)
	refusedToken = "999999:" + strings.Repeat("r", 30)
)

type identity struct {
	id, email, role, state string
	verified               bool
}

type fakeKratos struct {
	mu       sync.Mutex
	users    map[string]identity // by cookie
	logout   string              // logout_url answer, empty for a failure
	down     bool
	sessions int
}

func (f *fakeKratos) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	cookie, _ := r.Cookie(kratos.Cookie)
	if f.down {
		w.WriteHeader(500)
		return
	}
	if r.URL.Path == "/self-service/logout/browser" {
		if f.logout == "" || cookie == nil {
			w.WriteHeader(500)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"logout_url": f.logout, "logout_token": "t"})
		return
	}
	if cookie != nil && cookie.Value == "aal1" {
		w.WriteHeader(403)
		io.WriteString(w, `{"error":{"id":"session_aal2_required"}}`)
		return
	}
	var u identity
	ok := false
	if cookie != nil {
		u, ok = f.users[cookie.Value]
	}
	if !ok {
		w.WriteHeader(401)
		return
	}
	json.NewEncoder(w).Encode(map[string]any{
		"id": "session-" + cookie.Value, "active": true, "expires_at": time.Now().Add(time.Hour),
		"identity": map[string]any{
			"id": u.id, "state": u.state,
			"metadata_public":      map[string]any{"role": u.role},
			"traits":               map[string]any{"email": u.email, "name": map[string]any{"first": "Test", "last": u.id}},
			"verifiable_addresses": []map[string]any{{"value": u.email, "via": "email", "verified": u.verified}},
		},
	})
}

type fakeTelegram struct {
	mu       sync.Mutex
	updates  []map[string]any
	nextID   int
	sent     []string
	sendCode int
	down     bool
}

func (f *fakeTelegram) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	down, code := f.down, f.sendCode
	f.mu.Unlock()
	if down {
		w.WriteHeader(500)
		return
	}
	if strings.Contains(r.URL.Path, refusedToken) {
		w.WriteHeader(401)
		io.WriteString(w, `{"ok":false,"error_code":401,"description":"Unauthorized"}`)
		return
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/getMe"):
		io.WriteString(w, `{"ok":true,"result":{"id":123456,"username":"example_watch_bot"}}`)
	case strings.HasSuffix(r.URL.Path, "/getUpdates"):
		f.mu.Lock()
		updates := f.updates
		f.updates = nil
		f.mu.Unlock()
		if updates == nil {
			updates = []map[string]any{}
		}
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": updates})
	default:
		var in struct{ Text string }
		json.NewDecoder(r.Body).Decode(&in)
		if code != 0 {
			w.WriteHeader(code)
			fmt.Fprintf(w, `{"ok":false,"error_code":%d,"description":"upstream detail %s"}`, code, goodToken)
			return
		}
		f.mu.Lock()
		f.sent = append(f.sent, in.Text)
		f.mu.Unlock()
		io.WriteString(w, `{"ok":true,"result":{}}`)
	}
}

// start queues a private /start message for the bot's next poll.
func (f *fakeTelegram) start(chat int64, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	f.updates = append(f.updates, map[string]any{"update_id": f.nextID, "message": map[string]any{"text": text, "chat": map[string]any{"id": chat, "type": "private", "username": "chat_user"}}})
}

type fakeSMTP struct {
	port int
	mu   sync.Mutex
	mail []string
	deny bool
}

func newSMTP(t *testing.T) *fakeSMTP {
	t.Helper()
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { l.Close() })
	f := &fakeSMTP{port: l.Addr().(*net.TCPAddr).Port}
	go func() {
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			go f.serve(c)
		}
	}()
	return f
}

func (f *fakeSMTP) serve(c net.Conn) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	fmt.Fprint(c, "220 mail.example.com\r\n")
	b := bufio.NewReader(c)
	for {
		line, e := b.ReadString('\n')
		if e != nil {
			return
		}
		f.mu.Lock()
		deny := f.deny
		f.mu.Unlock()
		switch verb := strings.ToUpper(strings.Fields(line + " x")[0]); verb {
		case "DATA":
			fmt.Fprint(c, "354 go\r\n")
			var body strings.Builder
			for {
				v, e := b.ReadString('\n')
				if e != nil {
					return
				}
				if v == ".\r\n" {
					break
				}
				body.WriteString(v)
			}
			f.mu.Lock()
			f.mail = append(f.mail, body.String())
			f.mu.Unlock()
			fmt.Fprint(c, "250 ok\r\n")
		case "RCPT":
			if deny {
				fmt.Fprint(c, "550 relay denied for secret-server-detail\r\n")
			} else {
				fmt.Fprint(c, "250 ok\r\n")
			}
		case "QUIT":
			fmt.Fprint(c, "221 bye\r\n")
			return
		default:
			fmt.Fprint(c, "250 ok\r\n")
		}
	}
}

// code extracts the six digits from the last verification message.
func (f *fakeSMTP) code(t *testing.T) string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.mail) == 0 {
		t.Fatal("no mail")
	}
	for _, part := range strings.Split(f.mail[len(f.mail)-1], "\r\n\r\n") {
		data, _, _ := strings.Cut(part, "--")
		plain, e := base64.StdEncoding.DecodeString(strings.NewReplacer("\r", "", "\n", "").Replace(data))
		if e != nil {
			continue
		}
		if _, after, ok := strings.Cut(string(plain), "Verification code: "); ok && len(after) >= 6 {
			return after[:6]
		}
	}
	t.Fatal("code missing")
	return ""
}

type noScan struct{}

func (noScan) Domain(context.Context, string) checker.Result   { return checker.Result{} }
func (noScan) SSL(context.Context, string, int) checker.Result { return checker.Result{} }

type env struct {
	t      *testing.T
	s      *db.Store
	h      http.Handler
	cfg    config.Config
	kratos *fakeKratos
	tg     *fakeTelegram
	smtp   *fakeSMTP
	bot    *telegram.BotManager
}

func newEnv(t *testing.T) *env {
	t.Helper()
	s, e := db.Open(filepath.Join(t.TempDir(), "x"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	k := &fakeKratos{logout: "https://id.example.com/self-service/logout?token=abc", users: map[string]identity{
		"user":  {id: "u1", email: "ops@example.com", verified: true},
		"other": {id: "u2", email: "other@example.org"},
		"admin": {id: "a1", email: "admin@example.com", role: "admin", verified: true},
		"off":   {id: "u3", email: "off@example.com", state: "inactive"},
	}}
	ks := httptest.NewServer(k)
	t.Cleanup(ks.Close)
	tg := &fakeTelegram{}
	ts := httptest.NewServer(tg)
	t.Cleanup(ts.Close)
	cfg := config.Config{
		Public: origin, KratosPublic: "https://id.example.com", Login: "https://auth.example.com/login",
		Settings: "https://auth.example.com/settings", Role: "admin", MaxAge: 300,
		Key: []byte(strings.Repeat("k", 32)), CSRF: []byte(strings.Repeat("c", 32)),
		Proxies: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
	}
	ctx, cancel := context.WithCancel(context.Background())
	bot := telegram.New(ctx, s, cfg.Key, ts.URL, cfg.Public)
	t.Cleanup(func() { cancel(); bot.Stop() })
	v := &env{t: t, s: s, cfg: cfg, kratos: k, tg: tg, smtp: newSMTP(t), bot: bot}
	v.h = New(Deps{Store: s, Config: cfg, Kratos: kratos.New(ks.URL), Bot: bot, Mail: email.EmailSender{Store: s, Key: cfg.Key}, Pool: worker.New(s, noScan{}, 1, nil)})
	return v
}

type response struct {
	code   int
	header http.Header
	raw    string
	body   map[string]any
}

// request sends a browser-like request; mutate may change headers before it runs.
func (v *env) request(cookie, method, path, body string, mutate ...func(*http.Request)) response {
	v.t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	r := httptest.NewRequest(method, path, reader)
	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: kratos.Cookie, Value: cookie})
	}
	if method != "GET" {
		r.Header.Set("Origin", origin)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		r.Header.Set("X-CSRF-Token", auth.Token(v.cfg.CSRF, "session-"+cookie))
	}
	for _, m := range mutate {
		m(r)
	}
	w := httptest.NewRecorder()
	v.h.ServeHTTP(w, r)
	out := response{code: w.Code, header: w.Header(), raw: w.Body.String()}
	json.Unmarshal(w.Body.Bytes(), &out.body)
	return out
}

// want runs a request and checks status and, for errors, the error code.
func (v *env) want(status int, code, cookie, method, path, body string) response {
	v.t.Helper()
	res := v.request(cookie, method, path, body)
	if res.code != status || code != "" && res.body["error"] != code {
		v.t.Fatalf("%s %s %s: got %d %s, want %d %s", cookie, method, path, res.code, res.raw, status, code)
	}
	if code != "" {
		if _, ok := res.body["message"].(string); !ok {
			v.t.Fatalf("%s %s: no message in %s", method, path, res.raw)
		}
	}
	return res
}

func (v *env) exec(query string, args ...any) {
	v.t.Helper()
	if _, e := v.s.Exec(query, args...); e != nil {
		v.t.Fatal(e)
	}
}

func (v *env) id(res response) string {
	v.t.Helper()
	n, ok := res.body["id"].(float64)
	if !ok {
		v.t.Fatal("no id in " + res.raw)
	}
	return strconv.Itoa(int(n))
}

func (v *env) configureSMTP() {
	v.t.Helper()
	v.want(200, "", "admin", "PUT", "/api/v1/admin/settings/smtp",
		fmt.Sprintf(`{"enabled":true,"host":"127.0.0.1","port":%d,"tls_mode":"none","username":"","from_address":"alerts@example.com","from_name":"GeekDomainWatch"}`, v.smtp.port))
}

func (v *env) configureBot() {
	v.t.Helper()
	v.want(200, "", "admin", "PUT", "/api/v1/admin/settings/telegram", `{"enabled":true,"bot_token":"`+goodToken+`"}`)
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(6 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("timeout: " + what)
}

func keys(t *testing.T, m map[string]any, want string) {
	t.Helper()
	got := []string{}
	for k := range m {
		got = append(got, k)
	}
	expected := strings.Fields(want)
	slices.Sort(got)
	slices.Sort(expected)
	if !slices.Equal(got, expected) {
		t.Fatalf("keys\n got %v\nwant %v", got, expected)
	}
}

func jsonText(v any) string { b, _ := json.Marshal(v); return string(b) }

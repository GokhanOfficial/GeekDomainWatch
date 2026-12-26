package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/crypto"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
)

func TestBot(t *testing.T) {
	s, e := db.Open(filepath.Join(t.TempDir(), "x"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	s.User("u", "", false, "")
	s.Issue("u", "telegram_link", "abc", "", time.Now().Unix()+600)
	var status atomic.Int32
	sent := make(chan string, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			fmt.Fprint(w, `{"ok":true,"result":{"id":12,"username":"ExampleBot"}}`)
		case strings.HasSuffix(r.URL.Path, "/getUpdates"):
			fmt.Fprint(w, `{"ok":true,"result":[]}`)
		default:
			if n := status.Load(); n != 0 {
				w.WriteHeader(int(n))
				fmt.Fprintf(w, `{"ok":false,"error_code":%d,"parameters":{"retry_after":33}}`, n)
				return
			}
			var v struct{ Text string }
			json.NewDecoder(r.Body).Decode(&v)
			sent <- v.Text
			fmt.Fprint(w, `{"ok":true,"result":{}}`)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	key := make([]byte, 32)
	token := "12:" + strings.Repeat("x", 30)
	m := New(ctx, s, key, srv.URL, "https://example.com")
	defer m.Stop()
	bot, e := m.GetMe(ctx, token)
	if e != nil || bot.Username != "ExampleBot" {
		t.Fatal(e)
	}
	enc, _ := crypto.Seal(key, token)
	s.Save(db.Settings{"telegram_enabled": "true", "telegram_bot_token_enc": enc})
	if e = m.Reload(); e != nil || m.Status() != "running" {
		t.Fatal(e)
	}
	var u Update
	u.Message.Chat.ID = 123
	u.Message.Text = "/start link_abc"
	u.Message.Chat.Type = "group"
	m.handle(ctx, token, u)
	p, _ := db.Profile(s, "u")
	if p.Bool("telegram_linked") {
		t.Fatal("group linked")
	}
	u.Message.Chat.Type = "private"
	m.handle(ctx, token, u)
	p, _ = db.Profile(s, "u")
	if p.Int("telegram_chat_id") != 123 {
		t.Fatal(p)
	}
	for len(sent) > 0 {
		<-sent
	}
	u.Message.Text = "/list"
	m.handle(ctx, token, u)
	if len(sent) == 0 || !strings.Contains(<-sent, "https://example.com") {
		t.Fatal("missing web redirect")
	}
	status.Store(429)
	if e = m.Send(ctx, 123, "test"); Retry(e) != 33 {
		t.Fatal(e)
	}
	status.Store(403)
	if e = m.Send(ctx, 123, "test"); !Blocked(e) {
		t.Fatal(e)
	}
	p, _ = db.Profile(s, "u")
	if !p.Bool("telegram_blocked") {
		t.Fatal("blocked")
	}
	s.Save(db.Settings{"telegram_enabled": "false"})
	m.Reload()
	if m.Status() != "stopped" {
		t.Fatal(m.Status())
	}
	if e = m.Configure(ctx, true, token, false); e != nil || m.Status() != "running" {
		t.Fatal(e)
	}
	data, _ := db.SettingsOf(s)
	if !strings.HasPrefix(data["telegram_bot_token_enc"], "enc:v1:") || data["telegram_bot_username"] != "ExampleBot" {
		t.Fatal("settings")
	}
	if e = m.Configure(ctx, true, "", false); e != nil {
		t.Fatal(e)
	}
	link, e := m.Link("u")
	if e != nil || !strings.HasPrefix(link.DeepLink, "https://t.me/ExampleBot?start=link_") || link.Username != "ExampleBot" {
		t.Fatal("link")
	}
	_, value, _ := strings.Cut(link.DeepLink, "link_")
	if link.Command != "/start link_"+value || link.Expires < time.Now().Unix() {
		t.Fatal("command")
	}
	if len(value) != 43 || s.Link(value, 124, "user") != nil {
		t.Fatal("token")
	}
	if e = m.Configure(ctx, false, "", true); e != nil || m.Status() != "unconfigured" {
		t.Fatal(e)
	}
	srv.Close()
	_, e = m.GetMe(ctx, token)
	if e == nil || strings.Contains(e.Error(), token) {
		t.Fatal("leak")
	}
}

func TestChunks(t *testing.T) {
	s := strings.Repeat("<b>Ö</b> &amp;\n", 900)
	parts := Chunks(s)
	if strings.Join(parts, "") != s {
		t.Fatal("lost content")
	}
	for _, p := range parts {
		if len(p) > 3800 || !utf8.ValidString(p) || !strings.HasSuffix(p, "\n") {
			t.Fatal("invalid chunk")
		}
	}
}

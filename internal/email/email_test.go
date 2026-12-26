package email

import (
	"bufio"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/crypto"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
)

func TestSMTP(t *testing.T) {
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	msg := make(chan string, 1)
	go func() {
		for range 5 {
			c, e := l.Accept()
			if e != nil {
				return
			}
			func() {
				defer c.Close()
				fmt.Fprint(c, "220 welcome\r\n")
				b := bufio.NewReader(c)
				for {
					s, e := b.ReadString('\n')
					if e != nil {
						return
					}
					switch strings.Fields(s)[0] {
					case "DATA":
						fmt.Fprint(c, "354 data\r\n")
						var body string
						for {
							v, e := b.ReadString('\n')
							if e != nil {
								return
							}
							if v == ".\r\n" {
								break
							}
							body += v
						}
						msg <- body
					case "QUIT":
						fmt.Fprint(c, "221 bye\r\n")
						return
					}
					fmt.Fprint(c, "250 ok\r\n")
				}
			}()
		}
	}()
	key := make([]byte, 32)
	enc, _ := crypto.Seal(key, "sensitive")
	s := db.Settings{"smtp_enabled": "true", "smtp_host": "127.0.0.1", "smtp_port": strconv.Itoa(l.Addr().(*net.TCPAddr).Port), "smtp_from_address": "a@example.com", "smtp_tls_mode": "none", "smtp_password_enc": enc}
	if e := Send(context.Background(), s, key, "b@example.com", "Test", "text", "<b>html</b>"); e != nil {
		t.Fatal(e)
	}
	m, e := mail.ReadMessage(strings.NewReader(<-msg))
	if e != nil {
		t.Fatal(e)
	}
	_, p, _ := mime.ParseMediaType(m.Header.Get("Content-Type"))
	parts := multipart.NewReader(m.Body, p["boundary"])
	for _, want := range []string{"text", "<b>html</b>"} {
		part, e := parts.NextPart()
		if e != nil {
			t.Fatal(e)
		}
		v, e := io.ReadAll(base64.NewDecoder(base64.StdEncoding, part))
		if e != nil || string(v) != want {
			t.Fatal(string(v), e)
		}
	}
	store, e := db.Open(filepath.Join(t.TempDir(), "x"))
	if e != nil {
		t.Fatal(e)
	}
	defer store.Close()
	store.User("u", "", false, "")
	store.User("other", "", false, "")
	sender := EmailSender{Store: store, Key: key}
	cfg := Config{Enabled: true, Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Mode: "none", From: "a@example.com"}
	if e = sender.Configure(cfg, "sensitive"); e != nil {
		t.Fatal(e)
	}
	if e = sender.Configure(cfg, ""); e != nil {
		t.Fatal(e)
	}
	settings, _ := db.SettingsOf(store)
	password, e := crypto.Open(key, settings["smtp_password_enc"])
	if e != nil || password != "sensitive" {
		t.Fatal("password lost")
	}
	ctx := context.Background()
	if e = sender.Test(ctx, "admin@example.com"); e != nil {
		t.Fatal(e)
	}
	<-msg
	expires, e := sender.Verify(ctx, "u", "alerts@example.com")
	if e != nil || expires < time.Now().Unix()+895 {
		t.Fatal(e)
	}
	m, e = mail.ReadMessage(strings.NewReader(<-msg))
	if e != nil {
		t.Fatal(e)
	}
	_, p, _ = mime.ParseMediaType(m.Header.Get("Content-Type"))
	part, e := multipart.NewReader(m.Body, p["boundary"]).NextPart()
	if e != nil {
		t.Fatal(e)
	}
	data, _ := io.ReadAll(base64.NewDecoder(base64.StdEncoding, part))
	code := regexp.MustCompile("[0-9]{6}").FindString(string(data))
	if code == "" || store.Confirm("other", code) == nil || store.Confirm("u", code) != nil || store.Confirm("u", code) == nil {
		t.Fatal("verification/replay")
	}
	if e = sender.TestUser(ctx, "u"); e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(<-msg, "To: alerts@example.com") {
		t.Fatal("address")
	}
	s["smtp_tls_mode"] = "starttls"
	if e = Send(context.Background(), s, key, "b@example.com", "Test", "", ""); e == nil || strings.Contains(e.Error(), "sensitive") {
		t.Fatal("downgrade or leak")
	}
	for _, bad := range []string{"a@example.com\r\nBcc: b@example.com", "Name <a@example.com>", "bad"} {
		if Valid(bad) {
			t.Fatal(bad)
		}
	}
}

package email

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/crypto"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
)

func Valid(v string) bool {
	a, e := mail.ParseAddress(v)
	return e == nil && a.Address == v && len(v) <= 254 && !strings.ContainsAny(v, "\r\n")
}

func message(from mail.Address, to, subject, text, html string) []byte {
	var b bytes.Buffer
	writer := multipart.NewWriter(&b)
	fmt.Fprintf(&b, "From: %s\r\nTo: %s\r\nDate: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=%q\r\n\r\n", from.String(), to, time.Now().Format(time.RFC1123Z), mime.QEncoding.Encode("utf-8", subject), writer.Boundary())
	for i, body := range []string{text, html} {
		kind := []string{"plain", "html"}[i]
		p, _ := writer.CreatePart(textproto.MIMEHeader{"Content-Type": {"text/" + kind + "; charset=utf-8"}, "Content-Transfer-Encoding": {"base64"}})
		data := base64.StdEncoding.EncodeToString([]byte(body))
		for len(data) > 0 {
			n := min(len(data), 76)
			fmt.Fprintln(p, data[:n])
			data = data[n:]
		}
	}
	writer.Close()
	return b.Bytes()
}

type insecurePlainAuth struct {
	user, pass string
}

func (a insecurePlainAuth) Start(_ *smtp.ServerInfo) (string, []byte, error) {
	return "PLAIN", []byte("\x00" + a.user + "\x00" + a.pass), nil
}

func (a insecurePlainAuth) Next(_ []byte, more bool) ([]byte, error) {
	if more {
		return nil, errors.New("unexpected server challenge")
	}
	return nil, nil
}

// Never propagate server responses or protocol errors. They may echo credentials.
func Send(ctx context.Context, s db.Settings, key []byte, to, subject, text, html string) error {
	from := mail.Address{Name: s["smtp_from_name"], Address: s["smtp_from_address"]}
	host, mode := s["smtp_host"], s["smtp_tls_mode"]
	if s["smtp_enabled"] != "true" || !Valid(to) || !Valid(from.Address) || strings.ContainsAny(from.Name+subject, "\r\n") || host == "" || (mode != "smtps" && mode != "starttls" && mode != "none") {
		return errors.New("smtp_configuration")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	raw, e := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(host, s["smtp_port"]))
	if e != nil {
		return errors.New("smtp_connect")
	}
	defer raw.Close()
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	raw.SetDeadline(deadline)
	cfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	conn := raw
	if mode == "smtps" {
		secure := tls.Client(raw, cfg)
		if secure.HandshakeContext(ctx) != nil {
			return errors.New("smtp_tls")
		}
		conn = secure
	}
	c, e := smtp.NewClient(conn, host)
	if e != nil {
		return errors.New("smtp_greeting")
	}
	defer c.Close()
	if mode == "starttls" && c.StartTLS(cfg) != nil {
		return errors.New("smtp_starttls")
	}
	if user := s["smtp_username"]; user != "" {
		pw, e := crypto.Open(key, s["smtp_password_enc"])
		var mech smtp.Auth = smtp.PlainAuth("", user, pw, host)
		if mode == "none" {
			mech = insecurePlainAuth{user: user, pass: pw}
		}
		if e != nil || c.Auth(mech) != nil {
			return errors.New("smtp_auth")
		}
	}
	if c.Mail(from.Address) != nil {
		return errors.New("smtp_from")
	}
	if c.Rcpt(to) != nil {
		return errors.New("smtp_recipient")
	}
	w, e := c.Data()
	if e != nil {
		return errors.New("smtp_data")
	}
	if _, e = w.Write(message(from, to, subject, text, html)); e != nil || w.Close() != nil {
		return errors.New("smtp_delivery")
	}
	c.Quit()
	return nil
}

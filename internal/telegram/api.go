package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"
)

type Bot struct {
	ID       int64
	Username string
}

type Update struct {
	ID      int64 `json:"update_id"`
	Message struct {
		Text string
		Chat struct {
			ID             int64
			Type, Username string
		}
	}
}

var ValidToken = regexp.MustCompile("^[0-9]{1,20}:[A-Za-z0-9_-]{20,128}$").MatchString
var unavailable = errors.New("telegram_unavailable")
var blocked = errors.New("telegram_blocked")
var refused = errors.New("telegram_refused")

// Refused reports that Telegram answered and rejected the token, as opposed to
// not being reachable.
func Refused(e error) bool { return errors.Is(e, refused) || errors.Is(e, blocked) }

type limited int

func (l limited) Error() string { return "telegram_rate_limited" }

func Retry(e error) int { var l limited; errors.As(e, &l); return int(l) }

func Blocked(e error) bool { return errors.Is(e, blocked) }

func (m *BotManager) call(ctx context.Context, token, method string, in, out any) error {
	if !ValidToken(token) {
		return unavailable
	}
	b, _ := json.Marshal(in)
	r, e := http.NewRequestWithContext(ctx, "POST", m.base+"/bot"+token+"/"+method, bytes.NewReader(b))
	if e != nil {
		return unavailable
	}
	r.Header.Set("Content-Type", "application/json")
	res, e := m.client.Do(r)
	if e != nil {
		return unavailable
	}
	defer res.Body.Close()
	var reply struct {
		OK         bool
		Result     json.RawMessage
		Code       int `json:"error_code"`
		Parameters struct {
			Retry int `json:"retry_after"`
		}
	}
	e = json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&reply)
	if res.StatusCode == 403 || reply.Code == 403 {
		return blocked
	}
	if res.StatusCode == 429 || reply.Code == 429 {
		return limited(max(1, reply.Parameters.Retry))
	}
	// Telegram answers 401 for a revoked token and 404 for an unknown one.
	if res.StatusCode == 401 || res.StatusCode == 404 || reply.Code == 401 || reply.Code == 404 {
		return refused
	}
	if e != nil || res.StatusCode != 200 || !reply.OK || out != nil && json.Unmarshal(reply.Result, out) != nil {
		return unavailable
	}
	return nil
}

func (m *BotManager) GetMe(ctx context.Context, token string) (Bot, error) {
	var bot Bot
	e := m.call(ctx, token, "getMe", struct{}{}, &bot)
	if e != nil {
		return Bot{}, e
	}
	if bot.ID <= 0 || bot.Username == "" {
		return Bot{}, unavailable
	}
	return bot, nil
}

// Digest lines are individually balanced HTML and bounded by DNS name length.
func Chunks(text string) []string {
	var parts []string
	for len(text) > 3800 {
		n := strings.LastIndexByte(text[:3800], '\n') + 1
		if n == 0 {
			n = 3800
			for !utf8.RuneStart(text[n]) {
				n--
			}
		}
		parts = append(parts, text[:n])
		text = text[n:]
	}
	if text != "" {
		parts = append(parts, text)
	}
	return parts
}

func (m *BotManager) send(ctx context.Context, token string, chat int64, text string) error {
	for _, part := range Chunks(text) {
		e := m.call(ctx, token, "sendMessage", map[string]any{"chat_id": chat, "text": part, "parse_mode": "HTML", "disable_web_page_preview": true}, nil)
		if Blocked(e) {
			m.store.Exec("UPDATE user_notification_settings SET telegram_blocked=1 WHERE telegram_chat_id=?", chat)
		}
		if e != nil {
			return e
		}
	}
	return nil
}

func (m *BotManager) Send(ctx context.Context, chat int64, text string) error {
	m.mu.Lock()
	token := m.token
	m.mu.Unlock()
	return m.send(ctx, token, chat, text)
}

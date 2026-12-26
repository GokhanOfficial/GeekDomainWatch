package telegram

import (
	"context"
	"html"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/crypto"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
)

type BotManager struct {
	configure     sync.Mutex
	ctx           context.Context
	store         *db.Store
	key           []byte
	base, public  string
	client        *http.Client
	mu            sync.Mutex
	token, status string
	cancel        context.CancelFunc
	done          chan struct{}
}

func New(ctx context.Context, s *db.Store, key []byte, base, public string) *BotManager {
	return &BotManager{ctx: ctx, store: s, key: key, base: base, public: public, status: "unconfigured", client: &http.Client{Timeout: 35 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (m *BotManager) Status() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.status == "running" && m.store.Meta("bot_last_error") != "" {
		return "error"
	}
	return m.status
}

// Ready reports whether a token is loaded, so messages can be sent.
func (m *BotManager) Ready() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.token != ""
}

func (m *BotManager) stop() {
	if m.cancel != nil {
		m.cancel()
		<-m.done
		m.cancel = nil
	}
	m.token = ""
	m.status = "stopped"
}

func (m *BotManager) Stop() { m.mu.Lock(); defer m.mu.Unlock(); m.stop() }

func (m *BotManager) Reload() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stop()
	s, e := db.SettingsOf(m.store)
	if e != nil {
		return e
	}
	if s["telegram_bot_token_enc"] == "" {
		m.status = "unconfigured"
		return nil
	}
	if s["telegram_enabled"] != "true" {
		return nil
	}
	token, e := crypto.Open(m.key, s["telegram_bot_token_enc"])
	if e != nil || !ValidToken(token) {
		m.status = "error"
		return unavailable
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancel = cancel
	m.token = token
	m.status = "running"
	m.done = make(chan struct{})
	m.store.SetMeta("bot_last_error", "")
	m.store.SetMeta("bot_heartbeat", strconv.FormatInt(time.Now().Unix(), 10))
	enc, missing := s["telegram_bot_token_enc"], s["telegram_bot_username"] == ""
	done := m.done
	go func() {
		defer close(done)
		var wg sync.WaitGroup
		defer wg.Wait()
		if missing {
			wg.Add(1)
			go func() { defer wg.Done(); m.identify(ctx, token, enc) }()
		}
		m.poll(ctx, token)
	}()
	return nil
}

// identify fills in the bot name when the token was stored while Telegram was
// unreachable (bootstrap seed). The row is only written while that same token is
// still configured and no name exists yet.
func (m *BotManager) identify(ctx context.Context, token, enc string) {
	for delay := 5 * time.Second; ctx.Err() == nil; delay = min(2*delay, 10*time.Minute) {
		attempt, cancel := context.WithTimeout(ctx, 5*time.Second)
		bot, e := m.GetMe(attempt, token)
		cancel()
		if e == nil {
			for key, value := range map[string]string{"telegram_bot_id": strconv.FormatInt(bot.ID, 10), "telegram_bot_username": bot.Username} {
				m.store.Exec(`INSERT INTO system_settings(key,value,updated_at) SELECT ?,?,unixepoch() FROM system_settings WHERE key='telegram_bot_token_enc' AND value=?
 ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at WHERE system_settings.value=''`, key, value, enc)
			}
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(delay):
		}
	}
}

func (m *BotManager) handle(ctx context.Context, token string, u Update) {
	msg := u.Message
	if msg.Chat.ID == 0 {
		return
	}
	reply := "Web paneli / Web panel: " + html.EscapeString(m.public)
	if link, ok := strings.CutPrefix(strings.TrimSpace(msg.Text), "/start link_"); ok && msg.Chat.Type == "private" && link != "" && m.store.Link(link, msg.Chat.ID, msg.Chat.Username) == nil {
		reply = "Hesap bağlandı / Account linked. " + reply
	}
	m.send(ctx, token, msg.Chat.ID, reply)
}

func (m *BotManager) poll(ctx context.Context, token string) {
	last, _ := strconv.ParseInt(m.store.Meta("bot_last_update_id"), 10, 64)
	if stuck, _ := strconv.ParseInt(m.store.Meta("bot_processing_update_id"), 10, 64); stuck > last {
		last = stuck
		m.store.SetMeta("bot_last_update_id", strconv.FormatInt(last, 10))
		m.store.SetMeta("bot_processing_update_id", "")
	}
	for ctx.Err() == nil {
		var updates []Update
		e := m.call(ctx, token, "getUpdates", map[string]any{"offset": last + 1, "timeout": 25, "allowed_updates": []string{"message"}}, &updates)
		if ctx.Err() != nil {
			return
		}
		m.store.SetMeta("bot_heartbeat", strconv.FormatInt(time.Now().Unix(), 10))
		delay := time.Second
		if e != nil {
			m.store.SetMeta("bot_last_error", e.Error())
			delay = time.Duration(max(3, Retry(e))) * time.Second
		} else {
			m.store.SetMeta("bot_last_error", "")
			for _, u := range updates {
				if u.ID <= last {
					continue
				}
				id := strconv.FormatInt(u.ID, 10)
				m.store.SetMeta("bot_processing_update_id", id)
				m.handle(ctx, token, u)
				last = u.ID
				m.store.SetMeta("bot_last_update_id", id)
				m.store.SetMeta("bot_processing_update_id", "")
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

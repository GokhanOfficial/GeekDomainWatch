package telegram

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"strconv"
	"strings"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/crypto"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
)

func (m *BotManager) Configure(ctx context.Context, enabled bool, token string, clear bool) error {
	m.configure.Lock()
	defer m.configure.Unlock()
	s, e := db.SettingsOf(m.store)
	if e != nil {
		return e
	}
	updated := db.Settings{"telegram_enabled": strconv.FormatBool(enabled)}
	if clear {
		if enabled || token != "" {
			return unavailable
		}
		updated["telegram_bot_token_enc"] = ""
		updated["telegram_bot_id"] = ""
		updated["telegram_bot_username"] = ""
	} else if enabled || token != "" {
		if token == "" {
			token, e = crypto.Open(m.key, s["telegram_bot_token_enc"])
			if e != nil {
				return e
			}
		} else {
			enc, e := crypto.Seal(m.key, token)
			if e != nil {
				return e
			}
			updated["telegram_bot_token_enc"] = enc
		}
		bot, e := m.GetMe(ctx, token)
		if e != nil {
			return e
		}
		updated["telegram_bot_id"] = strconv.FormatInt(bot.ID, 10)
		updated["telegram_bot_username"] = bot.Username
	}
	if e = m.store.Save(updated); e != nil {
		return e
	}
	if id, ok := updated["telegram_bot_id"]; ok && id != s["telegram_bot_id"] {
		m.Stop()
		if e = m.store.SetMeta("bot_last_update_id", "0"); e != nil {
			return e
		}
	}
	if clear || !enabled {
		_ = m.store.SetMeta("bot_last_error", "")
	}
	return m.Reload()
}

// Configured reports that the bot is enabled and complete enough for pairing.
func Configured(s db.Settings) bool {
	return s["telegram_enabled"] == "true" && s["telegram_bot_token_enc"] != "" && s["telegram_bot_username"] != ""
}

// Pairing is a one-time account link. Token is at most 43 characters, so the
// "link_" start parameter stays below Telegram's limit of 64.
type Pairing struct {
	DeepLink, Command, Username string
	Expires                     int64
}

func (m *BotManager) Link(uid string) (Pairing, error) {
	s, e := db.SettingsOf(m.store)
	if e != nil {
		return Pairing{}, e
	}
	if !Configured(s) {
		return Pairing{}, unavailable
	}
	name := strings.TrimPrefix(s["telegram_bot_username"], "@")
	b := make([]byte, 32)
	rand.Read(b)
	token := base64.RawURLEncoding.EncodeToString(b)
	expires := time.Now().Unix() + 600
	if e = m.store.Issue(uid, "telegram_link", token, "", expires); e != nil {
		return Pairing{}, e
	}
	return Pairing{DeepLink: "https://t.me/" + name + "?start=link_" + token, Command: "/start link_" + token, Username: name, Expires: expires}, nil
}

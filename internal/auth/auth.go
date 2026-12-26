package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"net/http"
	"net/netip"
	"sync"
	"time"
)

func Token(key []byte, id string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(id))
	return hex.EncodeToString(m.Sum(nil))
}

func Valid(r *http.Request, key []byte, id, origin string) bool {
	site := r.Header.Get("Sec-Fetch-Site")
	return origin != "" && r.Header.Get("Origin") == origin && (site == "" || site == "same-origin") && hmac.Equal([]byte(r.Header.Get("X-CSRF-Token")), []byte(Token(key, id)))
}

func IP(r *http.Request, trusted []netip.Prefix) string {
	peer, e := netip.ParseAddrPort(r.RemoteAddr)
	if e != nil {
		return "unknown"
	}
	a := peer.Addr().Unmap()
	for _, p := range trusted {
		if p.Contains(a) {
			if ip, e := netip.ParseAddr(r.Header.Get("X-Real-IP")); e == nil {
				return ip.Unmap().String()
			}
		}
	}
	return a.String()
}

type window struct {
	end   time.Time
	count int
}

type Limiter struct {
	mu      sync.Mutex
	entries map[string]window
	clean   time.Time
}

const maxLimiterEntries = 50000

func (l *Limiter) Wait(key string, limit int, d time.Duration) int {
	return l.WaitN(key, 1, limit, d)
}

func (l *Limiter) WaitN(key string, cost, limit int, d time.Duration) int {
	if cost <= 0 {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if l.entries == nil {
		l.entries = make(map[string]window)
	}
	if now.After(l.clean) || len(l.entries) >= maxLimiterEntries {
		for k, v := range l.entries {
			if !now.Before(v.end) {
				delete(l.entries, k)
			}
		}
		if len(l.entries) >= maxLimiterEntries {
			// Evict oldest windows when map is saturated.
			for k := range l.entries {
				delete(l.entries, k)
				if len(l.entries) < maxLimiterEntries*3/4 {
					break
				}
			}
		}
		l.clean = now.Add(time.Minute)
	}
	w := l.entries[key]
	if !now.Before(w.end) {
		w = window{end: now.Add(d)}
	}
	if w.count+cost > limit {
		return int(math.Ceil(w.end.Sub(now).Seconds()))
	}
	w.count += cost
	l.entries[key] = w
	return 0
}

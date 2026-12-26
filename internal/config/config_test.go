package config

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

func TestEnv(t *testing.T) {
	t.Setenv("APP_ENCRYPTION_KEY", "")
	if _, e := Load(true); e == nil {
		t.Fatal("missing key")
	}
	for _, key := range []string{strings.Repeat("00", 32), base64.StdEncoding.EncodeToString(make([]byte, 32))} {
		t.Setenv("APP_ENCRYPTION_KEY", key)
		c, e := Load(true)
		if e != nil || len(c.CSRF) != 32 || bytes.Equal(c.CSRF, c.Key) {
			t.Fatal(e)
		}
	}
	for k, v := range map[string]string{"APP_PUBLIC_URL": "ftp://example.com", "WORKER_CONCURRENCY": "33", "HEALTH_MAX_AGE_SECS": "59", "TRUSTED_PROXY_CIDRS": "bad", "LOG_LEVEL": "bad"} {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, v)
			if _, e := Load(true); e == nil {
				t.Fatal(k)
			}
		})
	}
}

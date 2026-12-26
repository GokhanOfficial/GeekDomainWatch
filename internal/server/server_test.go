package server

import (
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/config"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/db"
	"github.com/GokhanOfficial/GeekDomainWatch/internal/kratos"
)

func TestRefreshDoesNotSchedule(t *testing.T) {
	s, e := db.Open(filepath.Join(t.TempDir(), "x"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	s.User("u", "", false, "")
	s.Exec("INSERT INTO domains(user_id,name,next_check_at,created_at) VALUES('u','example.com',unixepoch()+86400,1)")
	var before, after int64
	if e = s.QueryRow("SELECT next_check_at FROM domains").Scan(&before); e != nil {
		t.Fatal(e)
	}
	h := New(Deps{Store: s, Config: config.Config{MaxAge: 60, Login: "https://auth.example.com/login", Public: "https://watch.example.com"}, Kratos: kratos.New("http://127.0.0.1:1")})
	check := func(path string, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != status || w.Header().Get("Content-Security-Policy") == "" {
			t.Fatal(path, w.Code)
		}
	}
	check("/healthz", 503)
	s.SetMeta("worker_heartbeat", strconv.FormatInt(time.Now().Unix(), 10))
	for range 30 {
		check("/", 200)
		check("/domains/1", 200)
		check("/healthz", 200)
		check("/livez", 200)
		check("/api/v1/domains", 401)
	}
	var n int
	s.QueryRow("SELECT count(*) FROM check_logs").Scan(&n)
	s.QueryRow("SELECT next_check_at FROM domains").Scan(&after)
	if n != 0 || before != after {
		t.Fatal("read triggered a check")
	}
}

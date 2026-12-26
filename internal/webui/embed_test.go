package webui

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSPA(t *testing.T) {
	for path, status := range map[string]int{"/": 200, "/domains/1": 200, "/assets/no.js": 404} {
		w := httptest.NewRecorder()
		Handler().ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != status || status == 200 && !strings.Contains(w.Body.String(), "GeekDomainWatch") {
			t.Fatal(path, w.Code)
		}
		if got := w.Header().Get("Cache-Control"); got != "no-store" {
			t.Fatalf("%s Cache-Control = %q, want no-store", path, got)
		}
	}
}

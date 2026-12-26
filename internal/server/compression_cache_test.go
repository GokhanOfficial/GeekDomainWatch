package server

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"

	"github.com/GokhanOfficial/GeekDomainWatch/web"
)

const wantCSP = "default-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; img-src 'self' data:"

func findEmbeddedAsset(t *testing.T, ext string) string {
	t.Helper()
	root, err := fs.Sub(web.Assets, "dist")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := fs.ReadDir(root, "assets")
	if err != nil {
		t.Skipf("embedded dist/assets not available: %v", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() && path.Ext(entry.Name()) == ext {
			return "/assets/" + entry.Name()
		}
	}
	t.Fatalf("no embedded asset with extension %s", ext)
	return ""
}

func gunzip(t *testing.T, body []byte) []byte {
	t.Helper()
	r, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	defer r.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("gzip read: %v", err)
	}
	return out
}

func assertSecurityHeaders(t *testing.T, h http.Header) {
	t.Helper()
	if got := h.Get("Content-Security-Policy"); got != wantCSP {
		t.Fatalf("CSP = %q, want %q", got, wantCSP)
	}
	if got := h.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q", got)
	}
	if got := h.Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("X-Frame-Options = %q", got)
	}
	if got := h.Get("Referrer-Policy"); got != "no-referrer" {
		t.Fatalf("Referrer-Policy = %q", got)
	}
}

func TestStaticCacheControl(t *testing.T) {
	v := newEnv(t)
	jsAsset := findEmbeddedAsset(t, ".js")
	cssAsset := findEmbeddedAsset(t, ".css")
	woff2Asset := findEmbeddedAsset(t, ".woff2")

	cases := []struct {
		path   string
		status int
		cache  string
	}{
		{"/", http.StatusOK, "no-store"},
		{"/domains/1", http.StatusOK, "no-store"},
		{"/notifications", http.StatusOK, "no-store"},
		{"/admin", http.StatusOK, "no-store"},
		{"/livez", http.StatusOK, "no-store"},
		{"/api/v1/domains", http.StatusUnauthorized, "no-store"},
		{"/assets/does-not-exist.js", http.StatusNotFound, "no-store"},
		{jsAsset, http.StatusOK, "public, max-age=31536000, immutable"},
		{cssAsset, http.StatusOK, "public, max-age=31536000, immutable"},
		{woff2Asset, http.StatusOK, "public, max-age=31536000, immutable"},
		{"/favicon.svg", http.StatusOK, "public, max-age=86400"},
		{"/theme-init.js", http.StatusOK, "public, max-age=86400"},
	}

	for _, tc := range cases {
		w := httptest.NewRecorder()
		v.h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if w.Code != tc.status {
			t.Fatalf("GET %s status = %d, want %d", tc.path, w.Code, tc.status)
		}
		if got := w.Header().Get("Cache-Control"); got != tc.cache {
			t.Fatalf("GET %s Cache-Control = %q, want %q", tc.path, got, tc.cache)
		}
		assertSecurityHeaders(t, w.Header())
	}

	// Authenticated API response also strictly keeps Cache-Control: no-store.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	req.AddCookie(&http.Cookie{Name: "ory_kratos_session", Value: "user"})
	w := httptest.NewRecorder()
	v.h.ServeHTTP(w, req)
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("GET /api/v1/me status=%d cache=%q", w.Code, w.Header().Get("Cache-Control"))
	}
	assertSecurityHeaders(t, w.Header())
}

func TestGzipCompression(t *testing.T) {
	v := newEnv(t)
	jsAsset := findEmbeddedAsset(t, ".js")
	cssAsset := findEmbeddedAsset(t, ".css")
	woff2Asset := findEmbeddedAsset(t, ".woff2")

	// Compressible responses are gzipped when Accept-Encoding includes gzip.
	compressiblePaths := []string{"/", jsAsset, cssAsset, "/favicon.svg", "/livez"}
	for _, p := range compressiblePaths {
		plain := httptest.NewRecorder()
		v.h.ServeHTTP(plain, httptest.NewRequest(http.MethodGet, p, nil))
		if plain.Code != http.StatusOK {
			t.Fatalf("plain GET %s = %d", p, plain.Code)
		}
		if plain.Header().Get("Content-Encoding") != "" {
			t.Fatalf("plain GET %s unexpectedly encoded: %q", p, plain.Header().Get("Content-Encoding"))
		}
		if !strings.Contains(plain.Header().Get("Vary"), "Accept-Encoding") {
			t.Fatalf("plain GET %s missing Vary: Accept-Encoding: %q", p, plain.Header().Get("Vary"))
		}

		req := httptest.NewRequest(http.MethodGet, p, nil)
		req.Header.Set("Accept-Encoding", "br, gzip;q=0.9")
		gz := httptest.NewRecorder()
		v.h.ServeHTTP(gz, req)
		if gz.Code != http.StatusOK {
			t.Fatalf("gzip GET %s = %d", p, gz.Code)
		}
		if got := gz.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("gzip GET %s Content-Encoding = %q, want gzip", p, got)
		}
		if !strings.Contains(gz.Header().Get("Vary"), "Accept-Encoding") {
			t.Fatalf("gzip GET %s missing Vary: Accept-Encoding", p)
		}
		if gz.Header().Get("Content-Length") != "" {
			t.Fatalf("gzip GET %s left uncompressed Content-Length = %q", p, gz.Header().Get("Content-Length"))
		}
		assertSecurityHeaders(t, gz.Header())
		if !bytes.Equal(gunzip(t, gz.Body.Bytes()), plain.Body.Bytes()) {
			t.Fatalf("gzip GET %s round-trip body mismatch", p)
		}
	}

	// Authenticated JSON API compresses cleanly and preserves Cache-Control: no-store.
	apiReq := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	apiReq.AddCookie(&http.Cookie{Name: "ory_kratos_session", Value: "user"})
	apiReq.Header.Set("Accept-Encoding", "gzip")
	apiW := httptest.NewRecorder()
	v.h.ServeHTTP(apiW, apiReq)
	if apiW.Code != http.StatusOK || apiW.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("GET /api/v1/me gzip status=%d enc=%q", apiW.Code, apiW.Header().Get("Content-Encoding"))
	}
	if apiW.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("GET /api/v1/me Cache-Control = %q, want no-store", apiW.Header().Get("Cache-Control"))
	}
	if !strings.Contains(string(gunzip(t, apiW.Body.Bytes())), "kratos_id") {
		t.Fatalf("gunzipped /api/v1/me missing expected JSON field")
	}

	// Already-compressed woff2 fonts MUST NOT be gzipped.
	fontReq := httptest.NewRequest(http.MethodGet, woff2Asset, nil)
	fontReq.Header.Set("Accept-Encoding", "gzip")
	fontW := httptest.NewRecorder()
	v.h.ServeHTTP(fontW, fontReq)
	if fontW.Code != http.StatusOK {
		t.Fatalf("GET %s = %d", woff2Asset, fontW.Code)
	}
	if got := fontW.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("GET %s Content-Encoding = %q, want empty", woff2Asset, got)
	}
	if got := fontW.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("GET %s Cache-Control = %q", woff2Asset, got)
	}

	// gzip;q=0 opts out of compression.
	qZeroReq := httptest.NewRequest(http.MethodGet, jsAsset, nil)
	qZeroReq.Header.Set("Accept-Encoding", "gzip;q=0")
	qZeroW := httptest.NewRecorder()
	v.h.ServeHTTP(qZeroW, qZeroReq)
	if qZeroW.Header().Get("Content-Encoding") != "" {
		t.Fatalf("gzip;q=0 unexpectedly compressed")
	}

	// HEAD requests MUST NOT be gzipped and keep empty body.
	headReq := httptest.NewRequest(http.MethodHead, jsAsset, nil)
	headReq.Header.Set("Accept-Encoding", "gzip")
	headW := httptest.NewRecorder()
	v.h.ServeHTTP(headW, headReq)
	if headW.Code != http.StatusOK || headW.Header().Get("Content-Encoding") != "" || headW.Body.Len() != 0 {
		t.Fatalf("HEAD %s status=%d enc=%q len=%d", jsAsset, headW.Code, headW.Header().Get("Content-Encoding"), headW.Body.Len())
	}

	// 204 No Content MUST NOT be gzipped or emit a gzip trailer.
	me := v.want(200, "", "user", "GET", "/api/v1/me", "")
	csrf := me.body["csrf_token"].(string)
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/me/data", strings.NewReader(`{"confirm":"DELETE"}`))
	delReq.AddCookie(&http.Cookie{Name: "ory_kratos_session", Value: "user"})
	delReq.Header.Set("Content-Type", "application/json")
	delReq.Header.Set("Origin", "https://watch.example.com")
	delReq.Header.Set("X-CSRF-Token", csrf)
	delReq.Header.Set("Accept-Encoding", "gzip")
	delW := httptest.NewRecorder()
	v.h.ServeHTTP(delW, delReq)
	if delW.Code != http.StatusNoContent || delW.Header().Get("Content-Encoding") != "" || delW.Body.Len() != 0 {
		t.Fatalf("204 DELETE status=%d enc=%q len=%d", delW.Code, delW.Header().Get("Content-Encoding"), delW.Body.Len())
	}
}

func TestGzipSkipsPrecompressedContentTypes(t *testing.T) {
	for _, ct := range []string{"font/woff2", "image/png", "image/webp", "application/octet-stream"} {
		h := withGzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", ct)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("binary-payload"))
		}))
		req := httptest.NewRequest(http.MethodGet, "/asset", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Header().Get("Content-Encoding") != "" {
			t.Fatalf("Content-Type %s unexpectedly compressed", ct)
		}
		if w.Body.String() != "binary-payload" {
			t.Fatalf("Content-Type %s body = %q", ct, w.Body.String())
		}
	}
}

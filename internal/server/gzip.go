package server

import (
	"compress/gzip"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

var gzipPool = sync.Pool{
	New: func() any {
		w, _ := gzip.NewWriterLevel(io.Discard, gzip.DefaultCompression)
		return w
	},
}

func withGzip(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") != "" || r.Header.Get("Range") != "" {
			next.ServeHTTP(w, r)
			return
		}
		gw := &gzipWriter{
			ResponseWriter: w,
			allowGzip:      r.Method != http.MethodHead && acceptsGzip(r.Header.Get("Accept-Encoding")),
		}
		defer gw.Close()
		next.ServeHTTP(gw, r)
	})
}

type gzipWriter struct {
	http.ResponseWriter
	allowGzip   bool
	wroteHeader bool
	gz          *gzip.Writer
}

func (gw *gzipWriter) WriteHeader(status int) {
	if gw.wroteHeader {
		return
	}
	gw.wroteHeader = true
	h := gw.Header()
	compressible := compressibleContentType(h.Get("Content-Type"))
	if compressible {
		addVary(h, "Accept-Encoding")
	}
	bodyAllowed := status >= 200 && status != http.StatusNoContent && status != http.StatusNotModified
	if gw.allowGzip && compressible && bodyAllowed && h.Get("Content-Encoding") == "" {
		h.Set("Content-Encoding", "gzip")
		h.Del("Content-Length")
		h.Del("Accept-Ranges")
		gz := gzipPool.Get().(*gzip.Writer)
		gz.Reset(gw.ResponseWriter)
		gw.gz = gz
	}
	gw.ResponseWriter.WriteHeader(status)
}

func (gw *gzipWriter) Write(b []byte) (int, error) {
	if !gw.wroteHeader {
		if gw.Header().Get("Content-Type") == "" {
			gw.Header().Set("Content-Type", http.DetectContentType(b))
		}
		gw.WriteHeader(http.StatusOK)
	}
	if gw.gz != nil {
		return gw.gz.Write(b)
	}
	return gw.ResponseWriter.Write(b)
}

func (gw *gzipWriter) Flush() {
	if gw.gz != nil {
		_ = gw.gz.Flush()
	}
	if f, ok := gw.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (gw *gzipWriter) Unwrap() http.ResponseWriter {
	return gw.ResponseWriter
}

func (gw *gzipWriter) Close() {
	if gw.gz != nil {
		_ = gw.gz.Close()
		gw.gz.Reset(io.Discard)
		gzipPool.Put(gw.gz)
		gw.gz = nil
	}
}

func acceptsGzip(header string) bool {
	if header == "" {
		return false
	}
	for part := range strings.SplitSeq(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		enc, params, _ := strings.Cut(part, ";")
		if !strings.EqualFold(strings.TrimSpace(enc), "gzip") {
			continue
		}
		if qualityZero(params) {
			return false
		}
		return true
	}
	return false
}

func qualityZero(params string) bool {
	for param := range strings.SplitSeq(params, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(param), "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(k), "q") {
			continue
		}
		q, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return err == nil && q <= 0
	}
	return false
}

func compressibleContentType(ct string) bool {
	media, _, _ := strings.Cut(ct, ";")
	switch strings.ToLower(strings.TrimSpace(media)) {
	case "text/html", "text/css", "application/javascript", "text/javascript", "application/json", "image/svg+xml":
		return true
	default:
		return false
	}
}

func addVary(h http.Header, value string) {
	for _, existing := range h.Values("Vary") {
		for token := range strings.SplitSeq(existing, ",") {
			if strings.EqualFold(strings.TrimSpace(token), value) {
				return
			}
		}
	}
	h.Add("Vary", value)
}

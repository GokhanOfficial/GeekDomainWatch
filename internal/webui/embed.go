package webui

import (
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/GokhanOfficial/GeekDomainWatch/web"
)

const (
	cacheImmutable = "public, max-age=31536000, immutable"
	cacheStaticDay = "public, max-age=86400"
	cacheNoStore   = "no-store"
)

func Handler() http.Handler {
	root, _ := fs.Sub(web.Assets, "dist")
	files := http.FileServerFS(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p != "" && path.Ext(p) == "" {
			r = r.Clone(r.Context())
			r.URL.Path = "/"
			w.Header().Set("Cache-Control", cacheNoStore)
			files.ServeHTTP(w, r)
			return
		}
		switch {
		case p == "" || p == "index.html":
			w.Header().Set("Cache-Control", cacheNoStore)
		case strings.HasPrefix(p, "assets/") && fileExists(root, p):
			w.Header().Set("Cache-Control", cacheImmutable)
		case (p == "favicon.svg" || p == "theme-init.js") && fileExists(root, p):
			w.Header().Set("Cache-Control", cacheStaticDay)
		case fileExists(root, p):
			w.Header().Set("Cache-Control", cacheNoStore)
		default:
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Cache-Control", cacheNoStore)
			w.WriteHeader(http.StatusNotFound)
			if r.Method != http.MethodHead {
				_, _ = w.Write([]byte("404 page not found\n"))
			}
			return
		}
		files.ServeHTTP(w, r)
	})
}

func fileExists(root fs.FS, name string) bool {
	info, err := fs.Stat(root, name)
	return err == nil && !info.IsDir()
}

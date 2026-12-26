package webui

import (
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/GokhanOfficial/GeekDomainWatch/web"
)

func Handler() http.Handler {
	root, _ := fs.Sub(web.Assets, "dist")
	files := http.FileServerFS(root)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" {
			http.NotFound(w, r)
			return
		}
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p != "" && path.Ext(p) == "" {
			r = r.Clone(r.Context())
			r.URL.Path = "/"
		}
		files.ServeHTTP(w, r)
	})
}

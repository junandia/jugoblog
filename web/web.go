// Package web menyajikan file statis (CSS, JS, gambar) yang di-embed
// ke binary.
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed static
var staticFS embed.FS

// StaticHandler mengembalikan handler untuk isi folder static/.
// Direktori tidak pernah di-listing (temuan pentest L1 19 Des 2026):
// request ke direktori dijawab 404, hanya file yang disajikan.
func StaticHandler() http.Handler {
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err)
	}
	files := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rel := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if rel == "" || rel == "." {
			http.NotFound(w, r)
			return
		}
		if info, err := fs.Stat(sub, rel); err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
}

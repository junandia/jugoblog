// Package routes mendaftarkan semua URL aplikasi ke controller-nya.
// Pola URL mengikuti WordPress: /, /{slug}/, /kategori/{slug}/, dst.
package routes

import (
	"net/http"
	"strings"

	"github.com/junandia/jugoblog/internal/controllers"
	"github.com/junandia/jugoblog/web"
)

// New membuat handler berisi seluruh route JuGoBlog.
//
// File statis dilayani sebelum mux: pola subtree /static/ akan konflik
// dengan /{slug}/{$} di ServeMux (keduanya cocok untuk "/static/"),
// jadi prefix /static/ dicegat di sini. Route masa depan
// /kategori/{slug}/, /tag/{slug}/, /author/{slug}/, /admin/... tidak
// konflik dengan /{slug}/{$} karena jumlah segmennya beda, dan segmen
// reserved seperti "kategori" tanpa slug ditolak controller sebagai 404.
func New(home *controllers.HomeController) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", home.Index)
	mux.HandleFunc("GET /healthz", home.Health)
	mux.HandleFunc("GET /{slug}/{$}", home.ShowPost)
	mux.HandleFunc("GET /{slug}", home.RedirectToSlash)
	mux.HandleFunc("GET /", home.NotFound)

	static := http.StripPrefix("/static/", web.StaticHandler())
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/static/") {
			static.ServeHTTP(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

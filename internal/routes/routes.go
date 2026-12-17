// Package routes mendaftarkan semua URL aplikasi ke controller-nya.
// Pola URL mengikuti WordPress: /, /{slug}/, /kategori/{slug}/, dst.
package routes

import (
	"net/http"

	"github.com/junandia/jugoblog/internal/controllers"
	"github.com/junandia/jugoblog/web"
)

// New membuat mux berisi seluruh route JuGoBlog.
// TODO (Sprint 2): tambah route /{slug}/ untuk halaman artikel.
// TODO (Sprint 4): tambah route /admin/... untuk login dan CRUD.
func New(home *controllers.HomeController) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", home.Index)
	mux.HandleFunc("GET /healthz", home.Health)
	mux.Handle("GET /static/", http.StripPrefix("/static/", web.StaticHandler()))
	return mux
}

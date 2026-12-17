// JuGoBlog — CMS blog Golang untuk junandia.my.id.
// Entry point: rakit config, view, controller, route, lalu jalankan server.
// Struktur MVC: models (data), views (template), controllers (logika HTTP).
package main

import (
	"log"
	"net/http"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/controllers"
	"github.com/junandia/jugoblog/internal/routes"
	"github.com/junandia/jugoblog/internal/views"
)

func main() {
	cfg := config.Load()

	v, err := views.New()
	if err != nil {
		log.Fatalf("gagal memuat template: %v", err)
	}

	home := controllers.NewHomeController(v)
	mux := routes.New(home)

	log.Printf("JuGoBlog jalan di http://localhost:%s", cfg.Port)
	log.Fatal(http.ListenAndServe(":"+cfg.Port, mux))
}

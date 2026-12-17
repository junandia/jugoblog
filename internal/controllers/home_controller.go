// Package controllers berisi logika HTTP (Controller pada MVC):
// terima request, ambil data dari models, kirim ke views.
package controllers

import (
	"fmt"
	"log"
	"net/http"

	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/views"
)

// HomeController menangani halaman depan dan health check.
type HomeController struct {
	views *views.Views
}

// NewHomeController membuat HomeController dengan renderer view.
func NewHomeController(v *views.Views) *HomeController {
	return &HomeController{views: v}
}

// homeData adalah data yang dikirim controller ke template home.
type homeData struct {
	Title string
	Posts []models.Post
}

// Index menampilkan halaman depan berisi daftar artikel.
// TODO (Sprint 3): ambil artikel published dari database, bukan dummy.
func (c *HomeController) Index(w http.ResponseWriter, r *http.Request) {
	data := homeData{
		Title: "JuGoBlog",
		Posts: models.DummyPosts(),
	}
	if err := c.views.Render(w, "home", data); err != nil {
		log.Printf("render home: %v", err)
		http.Error(w, "terjadi kesalahan", http.StatusInternalServerError)
	}
}

// Health dipakai untuk cek server hidup (deploy & test).
func (c *HomeController) Health(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintln(w, "OK")
}

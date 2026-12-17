// Package controllers berisi logika HTTP (Controller pada MVC):
// terima request, ambil data dari models, kirim ke views.
package controllers

import (
	"errors"
	"fmt"
	"log"
	"net/http"

	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/views"
)

// HomeController menangani halaman depan, artikel, 404, dan health check.
type HomeController struct {
	views *views.Views
}

// NewHomeController membuat HomeController dengan renderer view.
func NewHomeController(v *views.Views) *HomeController {
	return &HomeController{views: v}
}

// reservedSlugs adalah segmen URL yang bukan slug artikel: route masa
// depan (/kategori/, /tag/, /author/, /admin/, /feed/) dan file khusus
// WordPress/SEO. Segmen ini tidak boleh tertangkap route /{slug}/.
var reservedSlugs = map[string]bool{
	"kategori": true, "tag": true, "author": true, "admin": true,
	"static": true, "healthz": true, "feed": true,
	"sitemap.xml": true, "robots.txt": true, "ads.txt": true,
	"wp-admin": true, "wp-login.php": true,
}

type homeData struct {
	Title string
	Posts []models.Post
}

// Index menampilkan halaman depan berisi daftar artikel terbit.
// TODO (Sprint 3): ambil artikel published dari database, bukan dummy.
func (c *HomeController) Index(w http.ResponseWriter, r *http.Request) {
	data := homeData{Title: "JuGoBlog", Posts: models.PublishedPosts()}
	c.render(w, "home", data, http.StatusOK)
}

type postData struct {
	Title        string
	Post         models.Post
	CategoryName string
}

// ShowPost menampilkan satu artikel berdasarkan slug di URL /{slug}/.
// Slug tak dikenal (termasuk segmen reserved) membalas halaman 404.
func (c *HomeController) ShowPost(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if reservedSlugs[slug] {
		c.NotFound(w, r)
		return
	}
	post, err := models.FindPostBySlug(slug)
	if errors.Is(err, models.ErrPostNotFound) {
		c.NotFound(w, r)
		return
	}
	if err != nil {
		log.Printf("cari artikel %q: %v", slug, err)
		http.Error(w, "terjadi kesalahan", http.StatusInternalServerError)
		return
	}
	data := postData{
		Title:        post.Title + " — JuGoBlog",
		Post:         post,
		CategoryName: models.CategoryName(post.CategorySlug),
	}
	c.render(w, "post", data, http.StatusOK)
}

// RedirectToSlash mengarahkan /{slug} ke /{slug}/, bentuk kanonis
// URL WordPress yang dipakai JuGoBlog.
func (c *HomeController) RedirectToSlash(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/"+r.PathValue("slug")+"/", http.StatusMovedPermanently)
}

type notFoundData struct {
	Title string
}

// NotFound menampilkan halaman 404 dengan status 404.
func (c *HomeController) NotFound(w http.ResponseWriter, r *http.Request) {
	c.render(w, "notfound", notFoundData{Title: "404 — JuGoBlog"}, http.StatusNotFound)
}

// Health dipakai untuk cek server hidup (deploy & test).
func (c *HomeController) Health(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintln(w, "OK")
}

func (c *HomeController) render(w http.ResponseWriter, page string, data any, status int) {
	if err := c.views.Render(w, page, data, status); err != nil {
		log.Printf("render %s: %v", page, err)
		http.Error(w, "terjadi kesalahan", http.StatusInternalServerError)
	}
}

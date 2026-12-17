// Package controllers berisi logika HTTP (Controller pada MVC).
package controllers

import (
	"encoding/xml"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/views"
)

// App merakit dependency semua controller.
type App struct {
	Views   *views.Views
	Store   *models.Store
	Cfg     config.Config
	limiter *loginLimiter
}

// HomeController adalah nama lama App (kompatibilitas test Sprint 2).
type HomeController = App

func NewApp(v *views.Views, store *models.Store, cfg config.Config) *App {
	if store == nil {
		store = models.NewStore(nil)
	}
	return &App{Views: v, Store: store, Cfg: cfg, limiter: newLoginLimiter()}
}

// NewHomeController membuat App mode dummy tanpa database.
func NewHomeController(v *views.Views) *App {
	return NewApp(v, models.NewStore(nil), config.Load())
}

// Page adalah data dasar semua halaman (SEO + status login).
type Page struct {
	Title           string
	MetaDescription string
	FocusKeyword    string
	Canonical       string
	OGImage         string
	OGType          string
	NoIndex         bool
	Flash           string
	Error           string
	Active          string // menu admin aktif: dashboard, posts, taxonomy
	CSRF            string
	User            *models.User
}

func (a *App) page(w http.ResponseWriter, r *http.Request, title string) Page {
	p := Page{Title: title, NoIndex: a.Cfg.NoIndex, CSRF: ensureCSRF(w, r)}
	if u, ok := a.currentUser(r); ok {
		p.User = &u
	}
	if f := r.URL.Query().Get("flash"); f != "" {
		p.Flash = f
	}
	return p
}

func (a *App) absURL(path string) string {
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return a.Cfg.SiteURL + path
}

var reservedSlugs = map[string]bool{
	"kategori": true, "tag": true, "author": true, "admin": true,
	"static": true, "uploads": true, "healthz": true, "feed": true, "api": true,
	"sitemap.xml": true, "robots.txt": true, "ads.txt": true,
	"wp-admin": true, "wp-login.php": true,
}

type homeData struct {
	Page
	Posts []models.Post
}

func (a *App) Index(w http.ResponseWriter, r *http.Request) {
	posts, err := a.Store.PublishedPostsCtx(r.Context(), 20)
	if err != nil {
		a.serverError(w, "homepage", err)
		return
	}
	p := a.page(w, r, "Junandia — Tutorial Teknologi Praktis")
	p.MetaDescription = "Tutorial teknologi praktis untuk pemula: HP, laptop, aplikasi, keamanan akun, dan pemrograman."
	p.Canonical = a.Cfg.SiteURL + "/"
	a.render(w, "home", homeData{Page: p, Posts: posts}, http.StatusOK)
}

type postData struct {
	Page
	Post models.Post
}

func (a *App) ShowPost(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if reservedSlugs[slug] {
		a.NotFound(w, r)
		return
	}
	post, err := a.Store.PostBySlug(r.Context(), slug)
	if errors.Is(err, models.ErrPostNotFound) {
		if target, code, ok := a.Store.RedirectFor(r.Context(), "/"+slug+"/"); ok {
			http.Redirect(w, r, target, code)
			return
		}
		a.NotFound(w, r)
		return
	}
	if err != nil {
		a.serverError(w, "artikel", err)
		return
	}
	title := post.MetaTitle
	if title == "" {
		title = post.Title + " — Junandia"
	}
	p := a.page(w, r, title)
	p.MetaDescription = post.MetaDescription
	if p.MetaDescription == "" {
		p.MetaDescription = post.Excerpt
	}
	p.FocusKeyword = post.FocusKeyword
	p.Canonical = post.CanonicalURL
	if p.Canonical == "" {
		p.Canonical = a.absURL("/" + post.Slug + "/")
	}
	og := post.OGImageURL
	if og == "" {
		og = post.FeaturedImageURL
	}
	if og != "" {
		p.OGImage = a.absURL(og)
	}
	p.OGType = "article"
	a.render(w, "post", postData{Page: p, Post: post}, http.StatusOK)
}

type archiveData struct {
	Page
	ArchiveTitle string
	Posts        []models.Post
}

func (a *App) Archive(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		title, posts, err := a.Store.Archive(r.Context(), kind, slug)
		if errors.Is(err, models.ErrPostNotFound) {
			a.NotFound(w, r)
			return
		}
		if err != nil {
			a.serverError(w, "arsip", err)
			return
		}
		label := map[string]string{"kategori": "Kategori", "tag": "Tag", "author": "Author"}[kind]
		p := a.page(w, r, title+" — Junandia")
		p.MetaDescription = "Arsip " + strings.ToLower(label) + " " + title + " di Junandia."
		p.Canonical = a.absURL("/" + kind + "/" + slug + "/")
		a.render(w, "archive", archiveData{
			Page: p, ArchiveTitle: label + ": " + title, Posts: posts,
		}, http.StatusOK)
	}
}

func (a *App) RedirectToSlash(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/"+r.PathValue("slug")+"/", http.StatusMovedPermanently)
}

type notFoundData struct{ Page }

func (a *App) NotFound(w http.ResponseWriter, r *http.Request) {
	if target, code, ok := a.Store.RedirectFor(r.Context(), r.URL.Path); ok {
		http.Redirect(w, r, target, code)
		return
	}
	a.render(w, "notfound", notFoundData{Page: a.page(w, r, "404 — Junandia")}, http.StatusNotFound)
}

func (a *App) Health(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintln(w, "OK")
}

// --- SEO file: sitemap, robots, ads, RSS ---

type urlEntry struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}
type urlSet struct {
	XMLName xml.Name   `xml:"urlset"`
	Xmlns   string     `xml:"xmlns,attr"`
	URLs    []urlEntry `xml:"url"`
}

func (a *App) Sitemap(w http.ResponseWriter, r *http.Request) {
	posts, err := a.Store.SitemapEntries(r.Context())
	if err != nil {
		a.serverError(w, "sitemap", err)
		return
	}
	set := urlSet{Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	set.URLs = append(set.URLs, urlEntry{Loc: a.Cfg.SiteURL + "/"})
	for _, p := range posts {
		e := urlEntry{Loc: a.absURL("/" + p.Slug + "/")}
		if !p.UpdatedAt.IsZero() {
			e.LastMod = p.UpdatedAt.Format("2006-01-02")
		}
		set.URLs = append(set.URLs, e)
	}
	if cats, err := a.Store.Categories(r.Context()); err == nil {
		for _, c := range cats {
			set.URLs = append(set.URLs, urlEntry{Loc: a.absURL("/kategori/" + c.Slug + "/")})
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	fmt.Fprint(w, xml.Header)
	_ = xml.NewEncoder(w).Encode(set)
}

func (a *App) Robots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if a.Cfg.NoIndex {
		fmt.Fprint(w, "User-agent: *\nDisallow: /\n")
		return
	}
	fmt.Fprintf(w, "User-agent: *\nAllow: /\nDisallow: /admin/\n\nSitemap: %s/sitemap.xml\n", a.Cfg.SiteURL)
}

// AdsTxt isinya sama persis dengan ads.txt live junandia.my.id
// (diambil read-only 17 Des 2026; file live tidak diubah).
func (a *App) AdsTxt(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprint(w, "google.com, pub-2557125363391101, DIRECT, f08c47fec0942fa0\n")
}

type rssItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	PubDate     string `xml:"pubDate,omitempty"`
	Description string `xml:"description"`
}
type rssChannel struct {
	Title       string    `xml:"title"`
	Link        string    `xml:"link"`
	Description string    `xml:"description"`
	Items       []rssItem `xml:"item"`
}
type rssFeed struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}

func (a *App) Feed(w http.ResponseWriter, r *http.Request) {
	posts, err := a.Store.PublishedPostsCtx(r.Context(), 20)
	if err != nil {
		a.serverError(w, "feed", err)
		return
	}
	feed := rssFeed{Version: "2.0", Channel: rssChannel{
		Title: "Junandia", Link: a.Cfg.SiteURL + "/",
		Description: "Tutorial teknologi praktis untuk pemula",
	}}
	for _, p := range posts {
		item := rssItem{
			Title: p.Title, Link: a.absURL("/" + p.Slug + "/"),
			GUID: a.absURL("/" + p.Slug + "/"), Description: p.Excerpt,
		}
		if !p.PublishedAt.IsZero() {
			item.PubDate = p.PublishedAt.Format(time.RFC1123Z)
		}
		feed.Channel.Items = append(feed.Channel.Items, item)
	}
	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	fmt.Fprint(w, xml.Header)
	_ = xml.NewEncoder(w).Encode(feed)
}

func (a *App) render(w http.ResponseWriter, page string, data any, status int) {
	if err := a.Views.Render(w, page, data, status); err != nil {
		log.Printf("render %s: %v", page, err)
		http.Error(w, "terjadi kesalahan", http.StatusInternalServerError)
	}
}

func (a *App) serverError(w http.ResponseWriter, where string, err error) {
	log.Printf("%s: %v", where, err)
	http.Error(w, "terjadi kesalahan", http.StatusInternalServerError)
}

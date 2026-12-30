// Package controllers berisi logika HTTP (Controller pada MVC).
package controllers

import (
	"encoding/xml"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/linkmonitor"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/monitoring"
	"github.com/junandia/jugoblog/internal/ogimage"
	"github.com/junandia/jugoblog/internal/version"
	"github.com/junandia/jugoblog/internal/views"
)

// App merakit dependency semua controller.
type App struct {
	Views   *views.Views
	Store   *models.Store
	Cfg     config.Config
	limiter *loginLimiter
	// installed true bila JuGoBlog sudah terinstall (ada admin).
	// Selama false, semua route diarahkan ke wizard /install/.
	installed atomic.Bool
	// mu melindungi pergantian Store/Cfg saat installer selesai;
	// request biasa memegang RLock lewat middleware routes.
	mu             sync.RWMutex
	installLimiter *loginLimiter
	wizardMu       sync.Mutex
	wizardSessions map[string]*wizardState
	// upgradeMu mencegah dua upgrade satu klik berjalan bersamaan.
	upgradeMu sync.Mutex
	// backupMu mencegah dua backup object storage bersamaan (#35).
	backupMu sync.Mutex
	// cache HTML halaman publik + peta redirect (page_cache.go).
	cache     *pageCache
	redirects *redirectMap
	// monitor metrik request + state alert webhook (monitoring.go).
	monitor *monitoring.Monitor
	alertMu sync.Mutex
	// alertLastSent cooldown per jenis alert; alertCfgOverride hanya
	// untuk test (konfigurasi tanpa database).
	alertLastSent    map[string]time.Time
	alertCfgOverride *alertConfig
	// alertCfgCached salinan konfigurasi alert terakhir yang berhasil
	// dibaca dari DB: wajib ada supaya alert "database mati" tetap bisa
	// terkirim saat settings tidak bisa dibaca dari database yang mati.
	alertCfgCached *alertConfig
	alertClient    *http.Client
	dbHealthy      bool
	dbHealthKnown  bool
	// cache setting site_noindex (TTL pendek, monitoring.go).
	noindexMu      sync.Mutex
	noindexSetting bool
	noindexExpiry  time.Time
	// indexnowMu mencegah dua pengiriman IndexNow bersamaan (#65).
	indexnowMu sync.Mutex
	// cache gambar OG otomatis per hash input (kartu #66).
	ogMu    sync.Mutex
	ogCache map[string][]byte
	ogOrder []string
	// rate-limit auto-translate per user (translate.go).
	translateMu   sync.Mutex
	translateHits map[int64][]time.Time
	// monitor broken link (link_monitor.go, kartu #62): satu
	// pemindaian berjalan pada satu waktu; linkCheckerOverride
	// hanya untuk test (pemeriksa eksternal palsu).
	linkScanMu          sync.Mutex
	linkScanRunning     bool
	linkCheckerOverride linkmonitor.Checker
	linkExternalClient  *http.Client
	// wawasan pencarian (search_insights.go, kartu #67): rate-limit
	// + dedupe pencatatan per hash IP di memori saja.
	searchMu   sync.Mutex
	searchHits map[string][]time.Time
	searchSeen map[string]time.Time
	// tautan afiliasi (affiliate.go, kartu #68): dedupe +
	// rate-limit pencatatan klik per hash IP di memori saja.
	affiliateMu   sync.Mutex
	affiliateHits map[string][]time.Time
	affiliateSeen map[string]time.Time
}

// HomeController adalah nama lama App (kompatibilitas test Sprint 2).
type HomeController = App

func NewApp(v *views.Views, store *models.Store, cfg config.Config) *App {
	if store == nil {
		store = models.NewStore(nil)
	}
	app := &App{Views: v, Store: store, Cfg: cfg, limiter: newLoginLimiter(),
		installLimiter: newLoginLimiter(), wizardSessions: map[string]*wizardState{},
		cache: newPageCache(), redirects: &redirectMap{},
		monitor: monitoring.New(), alertLastSent: map[string]time.Time{}}
	// Default terinstall bila store punya database; main() menurunkan
	// status ini bila database kosong/belum ada admin. Test lama yang
	// memakai NewHomeController (dummy) tetap berperilaku seperti dulu
	// karena main menandai mode installer secara eksplisit.
	app.installed.Store(store.DB != nil)
	// Hook IndexNow (#65): semua jalur SavePost/DeletePost lewat
	// store ini mengantre ping; keputusan aktif/noindex di hook.
	store.OnPostChange = app.indexNowPostChange
	return app
}

// NewHomeController membuat App mode dummy tanpa database.
func NewHomeController(v *views.Views) *App {
	app := NewApp(v, models.NewStore(nil), config.Load())
	app.installed.Store(true) // mode dummy lama untuk test/demo
	return app
}

// Installed melaporkan status instalasi.
func (a *App) Installed() bool { return a.installed.Load() }

// SetInstalled menandai status instalasi (dipakai main saat startup).
func (a *App) SetInstalled(v bool) { a.installed.Store(v) }

// Locking untuk middleware routes: request biasa RLock, installer
// mengambil Lock saat menukar Store/Cfg.
func (a *App) RLock()   { a.mu.RLock() }
func (a *App) RUnlock() { a.mu.RUnlock() }

// Page adalah data dasar semua halaman (SEO + status login).
type Page struct {
	Title           string
	MetaDescription string
	FocusKeyword    string
	Canonical       string
	OGImage         string
	OGImageWidth    int    // og:image:width (gambar OG otomatis #66)
	OGImageHeight   int    // og:image:height
	OGImageType     string // og:image:type, mis. image/png
	OGType          string
	NoIndex         bool
	Flash           string
	Error           string
	Active          string // menu admin aktif: dashboard, posts, taxonomy
	CSRF            string
	User            *models.User
	Categories      []models.Category // menu kategori frontend
	Pages           []models.Post     // halaman statis terbit untuk menu/footer
	SiteTitle       string
	SiteDescription string
	Today           string // "Kamis, 17 Desember 2026"
	Year            int
	Version         string
	JSONLD          []template.JS // structured data schema.org (marshal server, lihat structured_data.go)
	Lang            string        // bahasa halaman: id / en
	LangPrefix      string        // "" atau "/en"
	Labels          uiLabels      // label antarmuka sesuai Lang
	AltURLs         []altURL      // hreflang pasangan terjemahan (bila ada)
	SwitchID        string        // tautan pengalih ke versi Indonesia
	SwitchEN        string        // tautan pengalih ke versi Inggris
	Theme           string        // tema frontend: berita/minimal/gelap/majalah
	Accent          string        // warna aksen #rrggbb (opsional)
	CustomCSS       template.CSS  // CSS tambahan admin (tersanitasi)
	CustomHeader    template.HTML // HTML kustom setelah header (tersanitasi)
	CustomFooter    template.HTML // HTML kustom sebelum footer (tersanitasi)
	CustomBodyEnd   template.HTML // HTML kustom sebelum </body> (tersanitasi)
	PreloadImage    string        // URL gambar LCP untuk <link rel=preload> (kartu #58)
	PreloadSrcset   string        // imagesrcset preload yang sama
	PreloadSizes    string        // imagesizes preload yang sama
	FeedURL         string        // RSS khusus halaman ini (arsip kategori/tag/author)
	FeedTitle       string
}

// altURL satu tautan hreflang di head.
type altURL struct {
	Hreflang string
	URL      string
}

func (a *App) page(w http.ResponseWriter, r *http.Request, title string) Page {
	return a.pageLang(w, r, title, "id")
}

func (a *App) pageLang(w http.ResponseWriter, r *http.Request, title, lang string) Page {
	lang = models.NormalizeLanguage(lang)
	now := time.Now().In(models.Jakarta)
	today := views.HariTanggalID(now)
	if lang == "en" {
		today = views.HariTanggalEN(now)
	}
	p := Page{Title: title, NoIndex: a.EffectiveNoIndex(r.Context()), CSRF: ensureCSRF(w, r),
		Today: today, Year: now.Year(),
		SiteTitle: a.Cfg.SiteTitle, SiteDescription: a.Cfg.SiteDescription, Version: version.Current(),
		Lang: lang, LangPrefix: langPrefix(lang), Labels: labelsFor(lang),
		SwitchID: "/", SwitchEN: "/en/"}
	if cats, err := a.Store.PublicCategories(r.Context()); err == nil {
		p.Categories = cats
	}
	if pages, err := a.Store.PublicPagesLang(r.Context(), lang); err == nil {
		p.Pages = pages
	}
	if u, ok := a.currentUser(r); ok {
		p.User = &u
	}
	// Tema + multi-site: host terdaftar memakai judul/tema sendiri.
	site := a.currentSite(r)
	if site.ID > 1 {
		if site.Title != "" {
			p.SiteTitle = site.Title
		}
		if site.Description != "" {
			p.SiteDescription = site.Description
		}
		p.Theme = models.NormalizeTheme(site.Theme)
		p.Accent = site.Accent
	} else {
		if v, _ := a.Store.GetSetting(r.Context(), "theme"); v != "" {
			p.Theme = models.NormalizeTheme(v)
		} else {
			p.Theme = "berita"
		}
		p.Accent, _ = a.Store.GetSetting(r.Context(), "theme_accent")
	}
	a.loadCustomization(r, &p)
	if preview := r.URL.Query().Get("theme_preview"); preview != "" && p.User != nil {
		p.Theme = models.NormalizeTheme(preview)
	}
	if f := r.URL.Query().Get("flash"); f != "" {
		p.Flash = f
	}
	if e := r.URL.Query().Get("error"); e != "" {
		p.Error = e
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
	"static": true, "uploads": true, "healthz": true, "feed": true, "api": true, "mcp": true,
	"newsletter": true, "membership": true, "kontak": true, "contact": true, "form": true, "offline": true, "produk": true, "donasi": true, "sitemap.xml": true, "sitemap-images.xml": true, "sitemap-news.xml": true, "robots.txt": true, "ads.txt": true,
	"wp-admin": true, "wp-login.php": true, "cari": true, "install": true, "en": true,
	"seri": true, "series": true, "og": true, "go": true,
}

type categorySection struct {
	Category models.Category
	Posts    []models.Post
}

type homeData struct {
	Page
	Posts      []models.Post
	Hero       *models.Post
	Highlights []models.Post
	Grid       []models.Post
	Sections   []categorySection
	Latest     []models.Post
}

func (a *App) Index(w http.ResponseWriter, r *http.Request) { a.IndexLang("id")(w, r) }

// IndexLang homepage satu bahasa (id di /, en di /en/).
func (a *App) IndexLang(lang string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lang = models.NormalizeLanguage(lang)
		posts, err := a.Store.PublishedPostsCtxLang(r.Context(), 30, lang)
		if err != nil {
			a.serverError(w, "homepage", err)
			return
		}
		p := a.pageLang(w, r, a.Cfg.SiteTitle+" — "+a.Cfg.SiteDescription, lang)
		p.MetaDescription = a.Cfg.SiteDescription
		p.Canonical = a.Cfg.SiteURL + langPrefix(lang) + "/"
		p.JSONLD = a.homeJSONLDFor(lang)
		p.AltURLs = []altURL{
			{Hreflang: "id", URL: a.Cfg.SiteURL + "/"},
			{Hreflang: "en", URL: a.Cfg.SiteURL + "/en/"},
			{Hreflang: "x-default", URL: a.Cfg.SiteURL + "/"},
		}
		posts = a.filterPostsForSite(r, posts)
		data := homeData{Page: p, Posts: posts}
		if len(posts) > 0 {
			data.Hero = &posts[0]
		}
		if len(posts) > 1 {
			end := 5
			if len(posts) < end {
				end = len(posts)
			}
			data.Highlights = posts[1:end]
		}
		if len(posts) > 5 {
			end := 14
			if len(posts) < end {
				end = len(posts)
			}
			data.Grid = posts[5:end]
		}
		if data.Hero != nil && data.Hero.FeaturedImageURL != "" {
			data.Page.PreloadImage = data.Hero.FeaturedPreloadURL()
			data.Page.PreloadSrcset = data.Hero.FeaturedSrcset()
			data.Page.PreloadSizes = "(max-width: 980px) 100vw, 760px"
		}
		data.Latest = posts
		if len(data.Latest) > 6 {
			data.Latest = data.Latest[:6]
		}
		// Seksi per kategori: maks 4 kategori yang punya artikel.
		for _, cat := range p.Categories {
			if len(data.Sections) >= 4 {
				break
			}
			_, catPosts, err := a.Store.ArchiveLang(r.Context(), "kategori", cat.Slug, lang)
			if err != nil || len(catPosts) == 0 {
				continue
			}
			catPosts = a.filterPostsForSite(r, catPosts)
			if len(catPosts) == 0 {
				continue
			}
			if len(catPosts) > 3 {
				catPosts = catPosts[:3]
			}
			data.Sections = append(data.Sections, categorySection{Category: cat, Posts: catPosts})
		}
		a.render(w, "home", data, http.StatusOK)
	}
}

// latestPosts artikel terbaru untuk sidebar (label jujur "Terbaru";
// belum ada view count, jadi tidak ada klaim "terpopuler").
func (a *App) latestPosts(r *http.Request, excludeSlug string, limit int) []models.Post {
	return a.latestPostsLang(r, excludeSlug, limit, "id")
}

func (a *App) latestPostsLang(r *http.Request, excludeSlug string, limit int, lang string) []models.Post {
	// Ambil lebih banyak lalu filter isolasi multi-site, supaya
	// sidebar situs tambahan tidak bocor judul situs utama dan
	// tetap terisi sampai limit dari artikel situs itu sendiri.
	posts, err := a.Store.PublishedPostsCtxLang(r.Context(), 30, lang)
	if err != nil {
		return nil
	}
	posts = a.filterPostsForSite(r, posts)
	var out []models.Post
	for _, p := range posts {
		if p.Slug != excludeSlug {
			out = append(out, p)
		}
		if len(out) >= limit {
			break
		}
	}
	return out
}

type postData struct {
	Page
	Post      models.Post
	Comments  []models.Comment
	TOC       []tocEntry // terisi hanya bila heading h2/h3 >= 3
	Related   []models.Post
	Latest    []models.Post
	SeriesBox *seriesBox // kotak seri (kartu #63), nil bila tanpa seri
	AuthorBox *authorBox // kotak author (kartu #64), nil untuk halaman statis
	// AffiliateDisclosure teks pengungkapan afiliasi dwibahasa
	// (kartu #68); kosong kecuali fitur ON dan artikel memuat
	// tautan afiliasi aktif. Selama fitur OFF selalu kosong dan
	// anchor /go/... disembunyikan dari isi tampil.
	AffiliateDisclosure string
}

func (a *App) ShowPost(w http.ResponseWriter, r *http.Request) { a.ShowPostLang("id")(w, r) }

// ShowPostLang artikel/halaman satu bahasa.
func (a *App) ShowPostLang(lang string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lang = models.NormalizeLanguage(lang)
		slug := r.PathValue("slug")
		if reservedSlugs[slug] {
			a.NotFound(w, r)
			return
		}
		post, err := a.Store.PostBySlugLang(r.Context(), slug, lang)
		if errors.Is(err, models.ErrPostNotFound) {
			if target, code, ok := a.Store.RedirectFor(r.Context(), langPrefix(lang)+"/"+slug+"/"); ok {
				redirectWithCacheHeaders(w, r, target, code)
				return
			}
			a.NotFound(w, r)
			return
		}
		if err != nil {
			a.serverError(w, "artikel", err)
			return
		}
		if !a.postVisibleOnSite(r, post.ID) {
			a.NotFound(w, r)
			return
		}
		// Judul/kategori kanonis untuk gambar OG otomatis (#66),
		// dicatat sebelum A/B test menimpa judul tampilan: endpoint
		// gambar membaca artikel dari database, jadi hash URL harus
		// dari judul asli, bukan varian A/B.
		ogPost := post
		// A/B test berjalan: varian deterministik tanpa cookie.
		if test, ok := a.Store.RunningABTest(r.Context(), post.ID); ok && post.Type == "post" {
			salt := time.Now().In(models.Jakarta).Format("2006-01-02")
			vh := models.VisitorHash(clientIP(r), r.UserAgent(), salt)
			variant := models.ABVariant(test.ID, vh)
			a.Store.RecordABEvent(r.Context(), test.ID, variant, "impression", vh)
			if variant == "a" {
				post.Title = test.TitleA
				if test.ImageA != "" {
					post.FeaturedImageURL = test.ImageA
					post.FeaturedImageWebPURL = ""
					post.FeaturedVariants = nil
					post.FeaturedImageWidth, post.FeaturedImageHeight = 0, 0
				}
			} else {
				post.Title = test.TitleB
				if test.ImageB != "" {
					post.FeaturedImageURL = test.ImageB
					post.FeaturedImageWebPURL = ""
					post.FeaturedVariants = nil
					post.FeaturedImageWidth, post.FeaturedImageHeight = 0, 0
				}
			}
		}
		title := post.MetaTitle
		if title == "" {
			title = post.Title + " — " + a.Cfg.SiteTitle
		}
		p := a.pageLang(w, r, title, lang)
		p.MetaDescription = post.MetaDescription
		if p.MetaDescription == "" {
			p.MetaDescription = post.Excerpt
		}
		p.FocusKeyword = post.FocusKeyword
		p.Canonical = post.CanonicalURL
		if p.Canonical == "" {
			p.Canonical = a.absURL(post.URLPath())
		}
		// Prioritas og:image: OG manual > featured manual > gambar
		// OG otomatis 1280x720 (kartu #66, fallback saja).
		og := post.OGImageURL
		if og == "" {
			og = post.FeaturedImageURL
		}
		if og != "" {
			p.OGImage = a.absURL(og)
		} else {
			path := a.ogImagePath(r, ogPost)
			p.OGImage = a.absURL(path)
			p.OGImageWidth = ogimage.Width
			p.OGImageHeight = ogimage.Height
			p.OGImageType = "image/png"
			// Transient untuk JSON-LD BlogPosting.image di bawah
			// (post lokal handler ini, tidak disimpan): structured
			// data ikut fallback yang sama dengan og:image.
			post.OGImageURL = path
		}
		p.OGType = "article"
		authorProfile := a.loadAuthorProfile(r, post)
		p.JSONLD = a.postJSONLD(post, p.Canonical, p.MetaDescription, &authorProfile)
		// hreflang hanya bila pasangan terjemahan benar-benar tampil
		// publik; artikel tanpa pasangan tidak mengklaim apa pun.
		if pair, err := a.Store.Translations(r.Context(), post); err == nil && len(pair) >= 2 {
			byLang := map[string]models.Post{}
			for _, t := range pair {
				byLang[t.Lang()] = t
				p.AltURLs = append(p.AltURLs, altURL{Hreflang: t.Lang(), URL: a.absURL(t.URLPath())})
			}
			if idPost, ok := byLang["id"]; ok {
				p.AltURLs = append(p.AltURLs, altURL{Hreflang: "x-default", URL: a.absURL(idPost.URLPath())})
				p.SwitchID = idPost.URLPath()
			}
			if enPost, ok := byLang["en"]; ok {
				p.SwitchEN = enPost.URLPath()
			}
		}
		a.applyPaywall(r, &post)
		// Daftar Isi otomatis: anchor id unik ke h2/h3; kotak TOC hanya
		// tampil bila heading >= 3. Artikel dummy (paragraf tanpa
		// ContentHTML) tidak punya TOC.
		var toc []tocEntry
		if post.ContentHTML != "" {
			processed, entries := processTOC(post.ContentHTML)
			post.ContentHTML = processed
			if len(entries) >= minTOCHeadings {
				toc = entries
			}
		}
		if post.FeaturedImageURL != "" {
			p.PreloadImage = post.FeaturedPreloadURL()
			p.PreloadSrcset = post.FeaturedSrcset()
			p.PreloadSizes = contentImageSizes
		}
		post.ContentHTML = a.enrichContentImages(r.Context(), post.ContentHTML)
		// Afiliasi (kartu #68): saat fitur OFF anchor /go/...
		// disembunyikan + tanpa disclosure; saat ON rel sponsored
		// dipaksakan + disclosure dwibahasa bila ada tautan aktif.
		affiliateDisclosure := ""
		post.ContentHTML, affiliateDisclosure = a.applyAffiliateRendering(r.Context(), lang, post.ContentHTML)
		related, _ := a.Store.RelatedPosts(r.Context(), post, 4)
		comments, _ := a.Store.ApprovedComments(r.Context(), post.ID)
		a.render(w, "post", postData{
			Page: p, Post: post, Comments: comments, TOC: toc, Related: a.filterPostsForSite(r, related),
			Latest: a.latestPostsLang(r, post.Slug, 5, lang), SeriesBox: a.buildSeriesBox(r, post),
			AuthorBox:           a.buildAuthorBox(r, post, authorProfile),
			AffiliateDisclosure: affiliateDisclosure,
		}, http.StatusOK)
	}
}

type archiveData struct {
	Page
	ArchiveTitle string
	Kind         string
	Posts        []models.Post
	Latest       []models.Post
	Series       []models.Series    // seri terkait (arsip kategori saja, kartu #63)
	Author       *authorProfileView // profil kaya (arsip author saja, kartu #64)
}

func (a *App) Archive(kind string) http.HandlerFunc { return a.ArchiveLang(kind, "id") }

// ArchiveLang arsip kategori/tag/author satu bahasa.
func (a *App) ArchiveLang(kind, lang string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lang = models.NormalizeLanguage(lang)
		slug := r.PathValue("slug")
		title, posts, err := a.Store.ArchiveLang(r.Context(), kind, slug, lang)
		if errors.Is(err, models.ErrPostNotFound) {
			a.NotFound(w, r)
			return
		}
		if err != nil {
			a.serverError(w, "arsip", err)
			return
		}
		labels := labelsFor(lang)
		label := map[string]string{"kategori": labels.Category, "tag": "Tag", "author": "Author"}[kind]
		p := a.pageLang(w, r, title+" — "+a.Cfg.SiteTitle, lang)
		if lang == "en" {
			p.MetaDescription = label + " archive: " + title + " on " + a.Cfg.SiteTitle + "."
		} else {
			p.MetaDescription = "Arsip " + strings.ToLower(label) + " " + title + " di " + a.Cfg.SiteTitle + "."
		}
		p.Canonical = a.absURL(archivePath(lang, kind, slug))
		p.FeedURL = archiveFeedPath(lang, kind, slug)
		p.FeedTitle = a.Cfg.SiteTitle + " — " + label + ": " + title + " RSS"
		p.SwitchID = archivePath("id", kind, slug)
		p.SwitchEN = archivePath("en", kind, slug)
		p.JSONLD = a.archiveJSONLDFor(title, p.Canonical, p.MetaDescription, lang)
		var relatedSeries []models.Series
		if kind == "kategori" {
			relatedSeries, _ = a.Store.SeriesForCategory(r.Context(), slug, lang)
		}
		archiveTitle := label + ": " + title
		var authorView *authorProfileView
		if kind == "author" {
			// Halaman author kaya (kartu #64): bio/sosial/keahlian
			// dari profil nyata; meta description dari bio bila ada,
			// OG image dari avatar, schema ProfilePage+Person.
			// Email author tidak pernah ikut ke template/schema.
			if author, err := a.Store.UserBySlug(r.Context(), slug); err == nil {
				view := buildAuthorProfile(author, lang)
				authorView = &view
				archiveTitle = labels.ArticlesBy + " " + author.DisplayName
				if view.Bio != "" {
					p.MetaDescription = truncateRunes(view.Bio, 160)
				}
				if author.AvatarURL != "" {
					p.OGImage = a.absURL(author.AvatarURL)
				}
				p.OGType = "profile"
				p.JSONLD = a.authorJSONLD(author, p.Canonical, p.MetaDescription, lang)
			}
		}
		a.render(w, "archive", archiveData{
			Page: p, ArchiveTitle: archiveTitle, Kind: kind,
			Posts: a.filterPostsForSite(r, posts), Latest: a.latestPostsLang(r, "", 5, lang),
			Series: relatedSeries, Author: authorView,
		}, http.StatusOK)
	}
}

func (a *App) RedirectToSlash(w http.ResponseWriter, r *http.Request) {
	prefix := ""
	if strings.HasPrefix(r.URL.Path, "/en/") {
		prefix = "/en"
	}
	http.Redirect(w, r, prefix+"/"+r.PathValue("slug")+"/", http.StatusMovedPermanently)
}

type searchData struct {
	Page
	Query       string
	Posts       []models.Post
	Total       int
	CurrentPage int
	TotalPages  int
	PrevPage    int // 0 bila tidak ada
	NextPage    int // 0 bila tidak ada
	Latest      []models.Post
}

// Search pencarian full-text /cari/?q=kata&page=2 (10 hasil/halaman,
// urut relevansi; kata pendek/stopword lewat fallback LIKE).
func (a *App) Search(w http.ResponseWriter, r *http.Request) { a.SearchLang("id")(w, r) }

// SearchLang pencarian satu bahasa (/cari/ atau /en/cari/).
func (a *App) SearchLang(lang string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lang = models.NormalizeLanguage(lang)
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		if len(q) > 100 {
			q = q[:100]
		}
		pageNum, _ := strconv.Atoi(r.URL.Query().Get("page"))
		res, err := a.Store.SearchPostsPageLang(r.Context(), q, pageNum, 10, lang)
		if err != nil {
			a.serverError(w, "pencarian", err)
			return
		}
		// Wawasan pencarian pembaca (kartu #67): catat kata kunci
		// + jumlah hasil teragregasi (bot/login/sensitif dilewati
		// di recordSearch; best-effort).
		a.recordSearch(r, lang, q, pageNum, res.Total)
		labels := labelsFor(lang)
		title := labels.SearchTitle + " — " + a.Cfg.SiteTitle
		if q != "" {
			title = labels.SearchResults + ": " + q + " — " + a.Cfg.SiteTitle
		}
		p := a.pageLang(w, r, title, lang)
		p.NoIndex = true // halaman hasil pencarian tidak diindeks
		if lang == "en" {
			p.MetaDescription = "Search articles on " + a.Cfg.SiteTitle + "."
		} else {
			p.MetaDescription = "Cari artikel di " + a.Cfg.SiteTitle + "."
		}
		data := searchData{
			Page: p, Query: q, Posts: a.filterPostsForSite(r, res.Posts), Total: res.Total,
			CurrentPage: res.Page, TotalPages: res.TotalPages,
			Latest: a.latestPostsLang(r, "", 5, lang),
		}
		if res.Page > 1 {
			data.PrevPage = res.Page - 1
		}
		if res.Page < res.TotalPages {
			data.NextPage = res.Page + 1
		}
		a.render(w, "search", data, http.StatusOK)
	}
}

type notFoundData struct {
	Page
	Latest []models.Post
}

func (a *App) NotFound(w http.ResponseWriter, r *http.Request) {
	if target, code, ok := a.Store.RedirectFor(r.Context(), r.URL.Path); ok {
		redirectWithCacheHeaders(w, r, target, code)
		return
	}
	// Log 404 publik teragregasi (kartu #62): path + referrer
	// tanpa query, tanpa IP mentah. Best-effort, tidak pernah
	// menggagalkan halaman 404-nya sendiri.
	a.recordNotFound(r)
	lang := "id"
	if strings.HasPrefix(r.URL.Path, "/en/") || r.URL.Path == "/en" {
		lang = "en"
	}
	a.render(w, "notfound", notFoundData{
		Page: a.pageLang(w, r, "404 — "+a.Cfg.SiteTitle, lang), Latest: a.latestPostsLang(r, "", 5, lang),
	}, http.StatusNotFound)
}

func (a *App) Health(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintln(w, "OK")
}

// --- SEO file: sitemap, robots, ads, RSS ---

type altLink struct {
	Rel      string `xml:"rel,attr"`
	Hreflang string `xml:"hreflang,attr"`
	Href     string `xml:"href,attr"`
}
type urlEntry struct {
	Loc     string    `xml:"loc"`
	LastMod string    `xml:"lastmod,omitempty"`
	Alt     []altLink `xml:"xhtml:link,omitempty"`
}
type urlSet struct {
	XMLName    xml.Name   `xml:"urlset"`
	Xmlns      string     `xml:"xmlns,attr"`
	XmlnsXHTML string     `xml:"xmlns:xhtml,attr"`
	URLs       []urlEntry `xml:"url"`
}

func (a *App) Sitemap(w http.ResponseWriter, r *http.Request) {
	posts, err := a.Store.SitemapEntries(r.Context())
	if err != nil {
		a.serverError(w, "sitemap", err)
		return
	}
	set := urlSet{Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9",
		XmlnsXHTML: "http://www.w3.org/1999/xhtml"}
	homeAlt := []altLink{
		{Rel: "alternate", Hreflang: "id", Href: a.Cfg.SiteURL + "/"},
		{Rel: "alternate", Hreflang: "en", Href: a.Cfg.SiteURL + "/en/"},
		{Rel: "alternate", Hreflang: "x-default", Href: a.Cfg.SiteURL + "/"},
	}
	set.URLs = append(set.URLs, urlEntry{Loc: a.Cfg.SiteURL + "/", Alt: homeAlt})
	set.URLs = append(set.URLs, urlEntry{Loc: a.Cfg.SiteURL + "/en/", Alt: homeAlt})
	// Pasangan terjemahan dari daftar yang sama (tanpa query ekstra):
	// xhtml:link hanya untuk group dengan dua bahasa tampil publik.
	groups := map[int64][]models.Post{}
	for _, p := range posts {
		if p.TranslationGroupID > 0 {
			groups[p.TranslationGroupID] = append(groups[p.TranslationGroupID], p)
		}
	}
	for _, p := range posts {
		e := urlEntry{Loc: a.absURL(p.URLPath())}
		if !p.UpdatedAt.IsZero() {
			e.LastMod = p.UpdatedAt.Format("2006-01-02")
		}
		if pair := groups[p.TranslationGroupID]; p.TranslationGroupID > 0 && len(pair) >= 2 {
			for _, t := range pair {
				e.Alt = append(e.Alt, altLink{Rel: "alternate", Hreflang: t.Lang(), Href: a.absURL(t.URLPath())})
				if t.Lang() == "id" {
					e.Alt = append(e.Alt, altLink{Rel: "alternate", Hreflang: "x-default", Href: a.absURL(t.URLPath())})
				}
			}
		}
		set.URLs = append(set.URLs, e)
	}
	if seriesList, err := a.Store.PublicSeries(r.Context()); err == nil {
		for _, sr := range seriesList {
			e := urlEntry{Loc: a.absURL(sr.URLPath())}
			if !sr.UpdatedAt.IsZero() {
				e.LastMod = sr.UpdatedAt.Format("2006-01-02")
			}
			set.URLs = append(set.URLs, e)
		}
	}
	if cats, err := a.Store.Categories(r.Context()); err == nil {
		for _, c := range cats {
			set.URLs = append(set.URLs, urlEntry{Loc: a.absURL("/kategori/" + c.Slug + "/")})
			set.URLs = append(set.URLs, urlEntry{Loc: a.absURL("/en/category/" + c.Slug + "/")})
		}
	}
	// Halaman author (kartu #64) hanya untuk author yang benar-benar
	// punya artikel tampil publik pada bahasa itu.
	for _, lang := range []string{"id", "en"} {
		if slugs, err := a.Store.PublicAuthorSlugs(r.Context(), lang); err == nil {
			for _, slug := range slugs {
				set.URLs = append(set.URLs, urlEntry{Loc: a.absURL(langPrefix(lang) + "/author/" + slug + "/")})
			}
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	fmt.Fprint(w, xml.Header)
	_ = xml.NewEncoder(w).Encode(set)
}

func (a *App) Robots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if a.EffectiveNoIndex(r.Context()) {
		fmt.Fprint(w, "User-agent: *\nDisallow: /\n")
		return
	}
	fmt.Fprintf(w, "User-agent: *\nAllow: /\nDisallow: /admin/\n\nSitemap: %s/sitemap.xml\nSitemap: %s/sitemap-images.xml\nSitemap: %s/sitemap-news.xml\n", a.Cfg.SiteURL, a.Cfg.SiteURL, a.Cfg.SiteURL)
}

// AdsTxt menyajikan isi ads.txt milik situs ini dari env ADS_TXT
// atau setting "ads_txt" (baris dipisah ";" atau newline). Belum
// diatur = 404, bukan publisher bawaan.
func (a *App) AdsTxt(w http.ResponseWriter, r *http.Request) {
	content := a.Cfg.AdsTxt
	if content == "" {
		content, _ = a.Store.GetSetting(r.Context(), "ads_txt")
	}
	content = strings.TrimSpace(strings.ReplaceAll(content, ";", "\n"))
	if content == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintln(w, content)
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
	Language    string    `xml:"language,omitempty"`
	Items       []rssItem `xml:"item"`
}
type rssFeed struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}

func (a *App) Feed(w http.ResponseWriter, r *http.Request) { a.FeedLang("id")(w, r) }

// FeedLang RSS satu bahasa (/feed/ atau /en/feed/).
func (a *App) FeedLang(lang string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lang = models.NormalizeLanguage(lang)
		posts, err := a.Store.PublishedPostsCtxLang(r.Context(), 20, lang)
		if err != nil {
			a.serverError(w, "feed", err)
			return
		}
		a.writeRSS(w, a.Cfg.SiteTitle, a.Cfg.SiteURL+langPrefix(lang)+"/",
			a.Cfg.SiteDescription, lang, posts)
	}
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

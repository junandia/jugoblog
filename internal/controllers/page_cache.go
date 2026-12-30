package controllers

// Middleware redirect + cache halaman publik.
//
// Redirect: aturan dari tabel redirects (dikelola di /admin/redirects)
// dicek SEBELUM routing publik, jadi URL lama langsung dialihkan
// tanpa render halaman 404 dulu. Peta redirect di-cache di memori
// (TTL pendek + invalidasi saat CRUD) supaya request publik tidak
// selalu query database; hit tetap dicatat ke database.
//
// Cache halaman: HTML homepage/artikel/arsip untuk pengunjung anonim
// disimpan di memori dengan TTL, dilengkapi ETag kuat (SHA-256 isi)
// dan Cache-Control siap CDN (public + s-maxage). If-None-Match yang
// cocok dibalas 304 tanpa body. Cache di-invalidasi total setiap
// konten berubah (artikel/kategori/tag/media/settings/redirect),
// jadi halaman basi tidak menunggu TTL. Yang TIDAK pernah di-cache:
// admin, installer, API, login, pencarian, feed/sitemap, request
// ber-query (flash dll), request dengan cookie sesi login atau
// header Authorization, dan respons non-200 / ber-Set-Cookie selain
// cookie CSRF anonim (cookie itu dibuang dari respons publik yang
// di-cache; form login/admin akan membuatnya lagi saat dibutuhkan,
// dan token CSRF tidak pernah tampil di template publik). Request
// ber-cookie member juga tidak di-cache: artikel premium yang dibuka
// member aktif tidak boleh tersimpan lalu disajikan penuh ke tamu
// (paywall bocor), dan sebaliknya member tidak boleh menerima versi
// terpotong dari cache tamu. Kunci cache memuat host efektif agar
// halaman satu situs multi-site tidak disajikan ke situs lain.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/junandia/jugoblog/internal/models"
)

const (
	// pageCacheTTL umur entri cache HTML di memori.
	pageCacheTTL = 5 * time.Minute
	// pageCacheControl: browser 60 detik, CDN (s-maxage) 5 menit,
	// boleh menyajikan basi sebentar sambil revalidasi di belakang.
	pageCacheControl = "public, max-age=60, s-maxage=300, stale-while-revalidate=60"
	pageCacheMax     = 256     // maks entri
	pageCacheMaxBody = 2 << 20 // maks ukuran satu halaman (2 MB)
	redirectCacheTTL = time.Minute
)

type pageCacheEntry struct {
	status      int
	contentType string
	body        []byte
	etag        string
	storedAt    time.Time
}

type pageCache struct {
	mu      sync.Mutex
	entries map[string]pageCacheEntry
	order   []string // urutan simpan untuk eviksi tertua
	ttl     time.Duration
	now     func() time.Time
}

func newPageCache() *pageCache {
	return &pageCache{entries: map[string]pageCacheEntry{}, ttl: pageCacheTTL, now: time.Now}
}

func (c *pageCache) get(key string) (pageCacheEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok {
		return pageCacheEntry{}, false
	}
	if c.now().Sub(e.storedAt) > c.ttl {
		delete(c.entries, key)
		return pageCacheEntry{}, false
	}
	return e, true
}

func (c *pageCache) put(key string, e pageCacheEntry) {
	if len(e.body) > pageCacheMaxBody {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.entries[key]; !exists {
		c.order = append(c.order, key)
	}
	e.storedAt = c.now()
	c.entries[key] = e
	for len(c.entries) > pageCacheMax && len(c.order) > 0 {
		oldest := c.order[0]
		c.order = c.order[1:]
		delete(c.entries, oldest)
	}
}

func (c *pageCache) invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = map[string]pageCacheEntry{}
	c.order = nil
}

// redirectMap adalah cache peta redirect: kunci path kanonis
// (tanpa trailing slash) -> aturan.
type redirectMap struct {
	mu       sync.Mutex
	byPath   map[string]models.Redirect
	loadedAt time.Time
	loaded   bool
}

func (m *redirectMap) invalidate() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loaded = false
	m.byPath = nil
}

// InvalidatePageCache mengosongkan cache HTML publik. Dipanggil
// setiap konten berubah: artikel, kategori, tag, media, settings,
// redirect, restore revisi, dan publikasi via API.
func (a *App) InvalidatePageCache() {
	if a.cache != nil {
		a.cache.invalidate()
	}
}

// InvalidateRedirects mengosongkan peta redirect + cache halaman
// (redirect baru bisa menelan halaman yang tadinya ter-cache).
func (a *App) InvalidateRedirects() {
	if a.redirects != nil {
		a.redirects.invalidate()
	}
	a.InvalidatePageCache()
}

func (a *App) lookupRedirect(r *http.Request) (models.Redirect, bool) {
	if a.Store == nil || a.Store.DB == nil {
		return models.Redirect{}, false
	}
	key := strings.TrimSuffix(r.URL.Path, "/")
	if key == "" {
		key = "/"
	}
	a.redirects.mu.Lock()
	stale := !a.redirects.loaded || time.Since(a.redirects.loadedAt) > redirectCacheTTL
	if stale {
		list, err := a.Store.ListRedirects(r.Context())
		if err != nil {
			a.redirects.mu.Unlock()
			log.Printf("muat peta redirect gagal, fallback query langsung: %v", err)
			target, code, ok := a.Store.RedirectFor(r.Context(), r.URL.Path)
			return models.Redirect{NewPath: target, StatusCode: code}, ok
		}
		byPath := make(map[string]models.Redirect, len(list))
		for _, rd := range list {
			byPath[strings.TrimSuffix(rd.OldPath, "/")] = rd
		}
		a.redirects.byPath = byPath
		a.redirects.loadedAt = time.Now()
		a.redirects.loaded = true
	}
	rd, ok := a.redirects.byPath[key]
	a.redirects.mu.Unlock()
	return rd, ok
}

// redirectExcludedPath path sistem yang tidak pernah dialihkan
// aturan redirect dan tidak di-cache.
func redirectExcludedPath(path string) bool {
	for _, p := range []string{"/admin", "/install", "/api", "/mcp", "/static", "/uploads", "/form", "/og", "/en/og", "/go"} {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}
	if strings.HasSuffix(path, "/feed/") {
		return true
	}
	switch path {
	case "/healthz", "/healthz/detail", "/sitemap.xml", "/sitemap-images.xml", "/sitemap-news.xml",
		"/robots.txt", "/ads.txt", "/feed", "/feed/", "/cari", "/cari/",
		"/kontak", "/kontak/", "/en/contact", "/en/contact/":
		return true
	}
	return false
}

// cacheablePublicPath hanya homepage, artikel/halaman /{slug}/, dan
// arsip /kategori|tag|author|seri/{slug}/, termasuk padanan
// Inggrisnya /en/, /en/{slug}/, /en/category|tag|author|series/{slug}/
// (audit 26 Des 2026: halaman EN sebelumnya tidak pernah masuk cache).
func cacheablePublicPath(path string) bool {
	if path == "/" || path == "/en/" {
		return true
	}
	if redirectExcludedPath(path) || !strings.HasSuffix(path, "/") {
		return false
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	switch {
	case len(parts) == 1:
		return parts[0] != "" && !reservedSlugs[parts[0]]
	case len(parts) == 2:
		if parts[0] == "en" {
			// Artikel Inggris; slug sistem EN bukan artikel.
			return parts[1] != "" && !reservedSlugs[parts[1]] &&
				parts[1] != "category" && parts[1] != "series"
		}
		return (parts[0] == "kategori" || parts[0] == "tag" || parts[0] == "author" || parts[0] == "seri") &&
			parts[1] != ""
	case len(parts) == 3:
		return parts[0] == "en" &&
			(parts[1] == "category" || parts[1] == "tag" || parts[1] == "author" || parts[1] == "series") &&
			parts[2] != ""
	}
	return false
}

func etagFor(body []byte) string {
	sum := sha256.Sum256(body)
	return `"` + hex.EncodeToString(sum[:]) + `"`
}

// ifNoneMatch cocok bila header If-None-Match memuat ETag ini
// (termasuk bentuk lemah W/"..." dan bintang *).
func ifNoneMatch(r *http.Request, etag string) bool {
	header := r.Header.Get("If-None-Match")
	if header == "" {
		return false
	}
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		part = strings.TrimPrefix(part, "W/")
		if part == "*" || part == etag {
			return true
		}
	}
	return false
}

const csrfPlaceholder = "__JB_CSRF_TOKEN__"

var csrfFieldRe = regexp.MustCompile(`(name="csrf" value=")[^"]+(")`)

func writeCached(w http.ResponseWriter, r *http.Request, e pageCacheEntry, cacheState string, age time.Duration) {
	h := w.Header()
	h.Set("Content-Type", e.contentType)
	h.Set("ETag", e.etag)
	h.Set("Cache-Control", pageCacheControl)
	body := e.body
	if bytes.Contains(body, []byte(csrfPlaceholder)) {
		// Form publik (komentar/newsletter): token per pengunjung
		// disuntikkan saat penyajian; HTML ter-cache menyimpan
		// placeholder. Shared cache/CDN tidak boleh menyimpan
		// token orang lain, jadi header dibuat private.
		token := ensureCSRF(w, r)
		body = bytes.ReplaceAll(body, []byte(csrfPlaceholder), []byte(token))
		h.Set("Cache-Control", "private, no-cache")
	}
	h.Set("X-Cache", cacheState)
	if age > 0 {
		h.Set("Age", strconv.Itoa(int(age.Seconds())))
	}
	if ifNoneMatch(r, e.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(e.status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}

// captureWriter merekam respons handler untuk disimpan ke cache.
type captureWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (c *captureWriter) Header() http.Header { return c.header }
func (c *captureWriter) WriteHeader(status int) {
	if c.status == 0 {
		c.status = status
	}
}
func (c *captureWriter) Write(p []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	return c.body.Write(p)
}

// redirectWithCacheHeaders mengalihkan dengan header cache yang
// benar: 301 boleh di-cache CDN/browser lama, 302 jangan.
func redirectWithCacheHeaders(w http.ResponseWriter, r *http.Request, target string, code int) {
	if code != http.StatusMovedPermanently && code != http.StatusFound {
		code = http.StatusMovedPermanently
	}
	if code == http.StatusMovedPermanently {
		w.Header().Set("Cache-Control", "public, max-age=3600, s-maxage=86400")
	} else {
		w.Header().Set("Cache-Control", "no-store")
	}
	http.Redirect(w, r, target, code)
}

// PublicMiddleware membungkus mux publik: redirect dulu, lalu cache
// halaman. Route admin/install/API/login/static/uploads tidak
// di-cache dan tidak dialihkan aturan redirect.
func (a *App) PublicMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if (r.Method != http.MethodGet && r.Method != http.MethodHead) ||
			redirectExcludedPath(r.URL.Path) || !a.Installed() {
			next.ServeHTTP(w, r)
			return
		}
		// 1) Redirect sebelum routing publik.
		if rd, ok := a.lookupRedirect(r); ok {
			if rd.ID > 0 {
				if err := a.Store.RecordRedirectHit(r.Context(), rd.ID); err != nil {
					log.Printf("catat hit redirect %s gagal: %v", rd.OldPath, err)
				}
			}
			target := rd.NewPath
			if r.URL.RawQuery != "" && !strings.Contains(target, "?") {
				target += "?" + r.URL.RawQuery
			}
			redirectWithCacheHeaders(w, r, target, rd.StatusCode)
			return
		}
		// 2) Cache halaman: hanya anonim tanpa query/sesi/otorisasi.
		_, hasSession := r.Cookie(sessionCookie)
		_, hasMember := r.Cookie(memberCookie)
		cacheable := cacheablePublicPath(r.URL.Path) &&
			r.URL.RawQuery == "" &&
			hasSession != nil &&
			hasMember != nil &&
			r.Header.Get("Authorization") == ""
		if !cacheable {
			next.ServeHTTP(w, r)
			return
		}
		key := effectiveHost(r) + "|" + r.URL.Path
		bypassRead := strings.Contains(r.Header.Get("Cache-Control"), "no-cache") ||
			r.Header.Get("Pragma") == "no-cache"
		if !bypassRead {
			if e, ok := a.cache.get(key); ok {
				writeCached(w, r, e, "HIT", a.cache.now().Sub(e.storedAt))
				return
			}
		}
		rec := &captureWriter{header: http.Header{}}
		next.ServeHTTP(rec, r)
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		body := rec.body.Bytes()
		contentType := rec.header.Get("Content-Type")
		// Buang cookie CSRF anonim dari respons publik (lihat catatan
		// di atas); Set-Cookie lain membuat respons tidak di-cache.
		cookies := rec.header.Values("Set-Cookie")
		kept := cookies[:0]
		for _, c := range cookies {
			if !strings.HasPrefix(c, csrfCookie+"=") {
				kept = append(kept, c)
			}
		}
		if len(kept) == 0 {
			rec.header.Del("Set-Cookie")
		} else {
			rec.header["Set-Cookie"] = kept
		}
		storable := rec.status == http.StatusOK &&
			strings.HasPrefix(contentType, "text/html") &&
			len(rec.header.Values("Set-Cookie")) == 0 &&
			len(body) <= pageCacheMaxBody
		if !storable {
			for k, vs := range rec.header {
				for _, v := range vs {
					w.Header().Add(k, v)
				}
			}
			if rec.status != http.StatusOK {
				// 404/500 publik jangan di-cache CDN: slug bisa
				// diterbitkan atau diberi redirect sesaat lagi.
				w.Header().Set("Cache-Control", "no-store")
			}
			w.WriteHeader(rec.status)
			if r.Method != http.MethodHead {
				_, _ = w.Write(body)
			}
			return
		}
		body = csrfFieldRe.ReplaceAll(body, []byte("${1}"+csrfPlaceholder+"${2}"))
		entry := pageCacheEntry{
			status: rec.status, contentType: contentType,
			body: append([]byte(nil), body...), etag: etagFor(body),
		}
		a.cache.put(key, entry)
		// Header lain dari handler (mis. X-Robots-Tag staging dari
		// middleware luar sudah di w; di sini hanya header handler).
		for k, vs := range rec.header {
			if strings.EqualFold(k, "Content-Type") || strings.EqualFold(k, "Content-Length") {
				continue
			}
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		writeCached(w, r, entry, "MISS", 0)
	})
}

package controllers

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/views"
)

func cacheTestApp(t *testing.T) *App {
	t.Helper()
	v, err := views.New()
	if err != nil {
		t.Fatalf("views.New(): %v", err)
	}
	app := NewApp(v, models.NewStore(nil), config.Config{SiteTitle: "Tes"})
	app.SetInstalled(true)
	return app
}

func TestPageCacheHitETag304DanInvalidasi(t *testing.T) {
	app := cacheTestApp(t)
	calls := 0
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		// Seperti page(): cookie CSRF anonim selalu dibuat.
		http.SetCookie(w, &http.Cookie{Name: csrfCookie, Value: "token-rahasia", Path: "/"})
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, "<html>versi %d</html>", calls)
	})
	h := app.PublicMiddleware(next)
	get := func(path string, headers map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	first := get("/", nil)
	if first.Code != 200 || first.Header().Get("X-Cache") != "MISS" {
		t.Fatalf("request pertama = %d X-Cache=%q, mau 200 MISS", first.Code, first.Header().Get("X-Cache"))
	}
	etag := first.Header().Get("ETag")
	if etag == "" || !strings.HasPrefix(etag, `"`) {
		t.Fatalf("ETag tidak valid: %q", etag)
	}
	cc := first.Header().Get("Cache-Control")
	for _, want := range []string{"public", "max-age=", "s-maxage="} {
		if !strings.Contains(cc, want) {
			t.Errorf("Cache-Control %q tidak berisi %q (siap CDN)", cc, want)
		}
	}
	if strings.Contains(first.Header().Get("Set-Cookie"), csrfCookie) {
		t.Error("cookie CSRF anonim bocor ke respons publik ter-cache")
	}

	second := get("/", nil)
	if second.Header().Get("X-Cache") != "HIT" || calls != 1 ||
		second.Body.String() != first.Body.String() || second.Header().Get("ETag") != etag {
		t.Errorf("request kedua bukan HIT dari cache: X-Cache=%q calls=%d body=%q",
			second.Header().Get("X-Cache"), calls, second.Body.String())
	}

	cond := get("/", map[string]string{"If-None-Match": etag})
	if cond.Code != http.StatusNotModified || cond.Body.Len() != 0 {
		t.Errorf("If-None-Match cocok = %d body %d byte, mau 304 kosong", cond.Code, cond.Body.Len())
	}
	weak := get("/", map[string]string{"If-None-Match": "W/" + etag})
	if weak.Code != http.StatusNotModified {
		t.Errorf("If-None-Match lemah = %d, mau 304", weak.Code)
	}

	// Invalidasi saat konten berubah: request berikutnya render ulang.
	app.InvalidatePageCache()
	third := get("/", nil)
	if third.Header().Get("X-Cache") != "MISS" || calls != 2 ||
		!strings.Contains(third.Body.String(), "versi 2") {
		t.Errorf("setelah invalidasi bukan MISS versi baru: X-Cache=%q calls=%d body=%q",
			third.Header().Get("X-Cache"), calls, third.Body.String())
	}
	if third.Header().Get("ETag") == etag {
		t.Error("ETag tidak berubah setelah isi berubah")
	}

	// Sesi login, query string, dan path non-publik tidak di-cache.
	before := calls
	get("/", nil, &http.Cookie{Name: sessionCookie, Value: "sesi"})
	get("/?flash=halo", nil)
	get("/admin/", nil)
	get("/cari/?q=go", nil)
	get("/feed/", nil)
	if calls != before+5 {
		t.Errorf("bypass cache gagal: handler dipanggil %d kali, mau %d", calls-before, 5)
	}
	// Entri cache lama tetap utuh untuk pengunjung anonim.
	if rec := get("/", nil); rec.Header().Get("X-Cache") != "HIT" {
		t.Errorf("cache anonim hilang setelah request bypass: X-Cache=%q", rec.Header().Get("X-Cache"))
	}
}

func TestPageCache404TidakDiCache(t *testing.T) {
	app := cacheTestApp(t)
	calls := 0
	h := app.PublicMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, "404")
	}))
	for i := 0; i < 2; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/belum-ada/", nil))
		if rec.Code != 404 || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("404 ke-%d = %d Cache-Control=%q, mau 404 no-store",
				i+1, rec.Code, rec.Header().Get("Cache-Control"))
		}
	}
	if calls != 2 {
		t.Errorf("404 ikut ter-cache: handler dipanggil %d kali, mau 2", calls)
	}
}

func TestRedirectMiddlewareSebelumRouting(t *testing.T) {
	app := cacheTestApp(t)
	// Peta redirect diisi manual (ID 0 = pencatatan hit dilewati di
	// test unit; hit sungguhan dibuktikan test integrasi database).
	app.Store = models.NewStore(&sql.DB{})
	app.redirects.byPath = map[string]models.Redirect{
		"/lama":      {OldPath: "/lama/", NewPath: "/baru/", StatusCode: 301},
		"/sementara": {OldPath: "/sementara/", NewPath: "https://example.com/", StatusCode: 302},
		"/admin/old": {OldPath: "/admin/old/", NewPath: "/baru/", StatusCode: 301},
	}
	app.redirects.loaded = true
	app.redirects.loadedAt = app.cache.now()
	routed := false
	h := app.PublicMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routed = true
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, "halaman")
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/lama/", nil))
	if rec.Code != 301 || rec.Header().Get("Location") != "/baru/" || routed {
		t.Errorf("redirect 301 = %d Location=%q routed=%v", rec.Code, rec.Header().Get("Location"), routed)
	}
	if !strings.Contains(rec.Header().Get("Cache-Control"), "s-maxage=") {
		t.Errorf("301 tanpa Cache-Control CDN: %q", rec.Header().Get("Cache-Control"))
	}
	// Varian tanpa trailing slash + query diteruskan.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/lama?utm=x", nil))
	if rec.Code != 301 || rec.Header().Get("Location") != "/baru/?utm=x" {
		t.Errorf("redirect varian slash = %d Location=%q", rec.Code, rec.Header().Get("Location"))
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/sementara/", nil))
	if rec.Code != 302 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("redirect 302 = %d Cache-Control=%q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	// Path sistem tidak pernah dialihkan aturan redirect.
	routed = false
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/admin/old/", nil))
	if !routed || rec.Code != 200 {
		t.Errorf("path admin ikut ter-redirect: routed=%v code=%d", routed, rec.Code)
	}
}

func TestCacheablePublicPath(t *testing.T) {
	for _, ok := range []string{"/", "/artikel/", "/kategori/umum/", "/tag/go/", "/author/admin/",
		"/en/", "/en/hello/", "/en/category/general/", "/en/tag/go/", "/en/author/admin/",
		"/seri/belajar-go/", "/en/series/learn-go/"} {
		if !cacheablePublicPath(ok) {
			t.Errorf("%s seharusnya cacheable", ok)
		}
	}
	for _, no := range []string{
		"/admin/", "/install/", "/api/posts", "/cari/", "/feed/",
		"/sitemap.xml", "/artikel", "/a/b/", "/kategori/", "/static/app.css",
		"/en/cari/", "/en/feed/", "/en/category/", "/en/a/b/", "/produk/", "/donasi/",
		"/seri/", "/en/series/", "/en/seri/belajar-go/",
	} {
		if cacheablePublicPath(no) {
			t.Errorf("%s seharusnya tidak cacheable", no)
		}
	}
}

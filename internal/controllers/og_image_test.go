package controllers

import (
	"bytes"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/ogimage"
)

func ogTestApp() *App {
	return &App{
		Store: models.NewStore(nil),
		Cfg:   config.Config{SiteURL: "https://contoh.test", SiteTitle: "Blog Contoh"},
	}
}

func TestOGBadgeDwibahasa(t *testing.T) {
	cases := []struct {
		post models.Post
		want string
	}{
		{models.Post{CategoryName: "Pemrograman"}, "Pemrograman"},
		{models.Post{Type: "post", Language: "id"}, "Artikel"},
		{models.Post{Type: "post", Language: "en"}, "Article"},
		{models.Post{Type: "page", Language: "id"}, "Halaman"},
		{models.Post{Type: "page", Language: "en"}, "Page"},
	}
	for _, c := range cases {
		if got := ogBadge(c.post); got != c.want {
			t.Errorf("ogBadge(%+v) = %q, mau %q", c.post, got, c.want)
		}
	}
}

func TestOGImagePathVersiHash(t *testing.T) {
	app := ogTestApp()
	req := httptest.NewRequest("GET", "/artikel-uji/", nil)
	post := models.Post{Slug: "artikel-uji", Title: "Judul Uji", CategoryName: "Aplikasi", Language: "id"}
	path := app.ogImagePath(req, post)
	if !strings.HasPrefix(path, "/og/artikel-uji.png?v=") {
		t.Fatalf("path ID = %q", path)
	}
	// Deterministik: input sama, path sama.
	if again := app.ogImagePath(req, post); again != path {
		t.Fatalf("path tidak deterministik: %q vs %q", path, again)
	}
	// Judul berubah = versi URL berubah (invalidasi cache).
	post.Title = "Judul Berubah"
	if changed := app.ogImagePath(req, post); changed == path {
		t.Fatal("judul berubah tetapi path OG sama")
	}
	// Kategori berubah juga menginvalidasi.
	post.Title = "Judul Uji"
	post.CategoryName = "Keamanan Akun"
	if changed := app.ogImagePath(req, post); changed == path {
		t.Fatal("kategori berubah tetapi path OG sama")
	}
	// Artikel Inggris di bawah /en/og/.
	post.CategoryName = "Aplikasi"
	post.Language = "en"
	if en := app.ogImagePath(req, post); !strings.HasPrefix(en, "/en/og/artikel-uji.png?v=") {
		t.Fatalf("path EN = %q", en)
	}
}

func TestOGRenderCachedDanETag304(t *testing.T) {
	app := ogTestApp()
	in := ogimage.Input{Title: "Judul Cache Uji", Badge: "Aplikasi", SiteName: "Blog Contoh", Lang: "id"}
	data, hash, err := app.ogRenderCached(in)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != ogimage.Width || cfg.Height != ogimage.Height {
		t.Fatalf("PNG cache = %dx%d err=%v", cfg.Width, cfg.Height, err)
	}
	again, hash2, err := app.ogRenderCached(in)
	if err != nil || hash2 != hash || !bytes.Equal(data, again) {
		t.Fatal("cache render tidak konsisten")
	}

	// If-None-Match cocok -> 304 tanpa body; tidak cocok -> 200.
	req := httptest.NewRequest("GET", "/og/x.png?v="+hash[:16], nil)
	req.Header.Set("If-None-Match", `"`+hash+`"`)
	rec := httptest.NewRecorder()
	writeOGImage(rec, req, data, hash, ogCacheControl(req, hash))
	if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Fatalf("ETag cocok = %d body %d byte, mau 304 kosong", rec.Code, rec.Body.Len())
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Fatalf("Cache-Control URL berversi = %q, mau immutable", cc)
	}

	req = httptest.NewRequest("GET", "/og/x.png", nil)
	rec = httptest.NewRecorder()
	writeOGImage(rec, req, data, hash, ogCacheControl(req, hash))
	if rec.Code != http.StatusOK || rec.Body.Len() != len(data) {
		t.Fatalf("tanpa ETag = %d body %d, mau 200 %d", rec.Code, rec.Body.Len(), len(data))
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if cc := rec.Header().Get("Cache-Control"); strings.Contains(cc, "immutable") {
		t.Fatalf("URL tanpa versi tidak boleh immutable: %q", cc)
	}
}

func TestOGPreviewHandler(t *testing.T) {
	app := ogTestApp()
	req := httptest.NewRequest("GET",
		"/admin/og-preview.png?title="+strings.Repeat("Judul+Panjang+", 30)+"&category=Aplikasi&lang=en", nil)
	rec := httptest.NewRecorder()
	app.OGPreview(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("pratinjau = %d", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "private, no-store" {
		t.Fatalf("Cache-Control pratinjau = %q, mau private no-store", cc)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
	if err != nil || cfg.Width != ogimage.Width || cfg.Height != ogimage.Height {
		t.Fatalf("PNG pratinjau = %dx%d err=%v", cfg.Width, cfg.Height, err)
	}
}

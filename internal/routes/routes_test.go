package routes_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/junandia/jugoblog/internal/controllers"
	"github.com/junandia/jugoblog/internal/routes"
	"github.com/junandia/jugoblog/internal/views"
)

func testMux(t *testing.T) http.Handler {
	t.Helper()
	v, err := views.New()
	if err != nil {
		t.Fatalf("views.New(): %v", err)
	}
	return routes.New(controllers.NewHomeController(v))
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestHomepageDaftarArtikel(t *testing.T) {
	rec := get(t, testMux(t), "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status %d, mau 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`href="/halo-dari-jugoblog/"`,
		`href="/routing-slug-di-go-tanpa-framework/"`,
		`href="/template-html-layout-bersama/"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("homepage tidak berisi link %s", want)
		}
	}
	if strings.Contains(body, "draft-yang-belum-terbit") {
		t.Error("artikel draft ikut tampil di homepage")
	}
}

func TestHalamanArtikelBySlug(t *testing.T) {
	rec := get(t, testMux(t), "/halo-dari-jugoblog/")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET slug valid status %d, mau 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"Halo dari JuGoBlog", "Kategori:", ">Umum</a>"} {
		if !strings.Contains(body, want) {
			t.Errorf("halaman artikel tidak berisi %q", want)
		}
	}
}

func TestSlugTakDikenal404(t *testing.T) {
	h := testMux(t)
	for _, path := range []string{
		"/slug-ngawur/", "/draft-yang-belum-terbit/",
		"/kategori/", "/tidak/ada/jalurnya",
	} {
		rec := get(t, h, path)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s status %d, mau 404", path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "404") {
			t.Errorf("GET %s tidak menampilkan halaman 404", path)
		}
	}
}

func TestAdsTxtBelumDiatur404(t *testing.T) {
	// Tanpa env ADS_TXT/setting ads_txt, tidak ada publisher bawaan.
	t.Setenv("ADS_TXT", "")
	rec := get(t, testMux(t), "/ads.txt")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /ads.txt belum diatur = %d, mau 404", rec.Code)
	}
}

func TestHealthz(t *testing.T) {
	rec := get(t, testMux(t), "/healthz")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "OK" {
		t.Fatalf("GET /healthz = %d %q, mau 200 OK", rec.Code, rec.Body.String())
	}
}

func TestSlugTanpaSlashRedirect(t *testing.T) {
	rec := get(t, testMux(t), "/halo-dari-jugoblog")
	if rec.Code != http.StatusMovedPermanently {
		t.Fatalf("GET slug tanpa slash status %d, mau 301", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/halo-dari-jugoblog/" {
		t.Errorf("Location = %q", loc)
	}
}

func TestSEOFilesDummy(t *testing.T) {
	h := testMux(t)
	for path, want := range map[string]string{
		"/sitemap.xml":    "halo-dari-jugoblog",
		"/robots.txt":     "Sitemap:",
		"/feed/":          "<rss",
		"/kategori/umum/": "Kategori: Umum",
	} {
		rec := get(t, h, path)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s status %d, mau 200", path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("GET %s tidak berisi %q", path, want)
		}
	}
}

func TestAdminRedirectLoginDanAPITolakTanpaToken(t *testing.T) {
	h := testMux(t)
	rec := get(t, h, "/admin/")
	if rec.Code != http.StatusSeeOther {
		t.Errorf("GET /admin/ tanpa login status %d, mau 303", rec.Code)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/posts", strings.NewReader(`{"title":"x","content":"y"}`))
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusUnauthorized {
		t.Errorf("POST /api/posts tanpa token status %d, mau 401", rec2.Code)
	}
}

func TestSecurityHeaders(t *testing.T) {
	rec := get(t, testMux(t), "/")
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("header X-Content-Type-Options hilang")
	}
	csp := rec.Header().Get("Content-Security-Policy")
	if csp == "" {
		t.Error("header CSP hilang")
	}
	// Temuan pentest L2: script tidak boleh lagi 'unsafe-inline'.
	if !strings.Contains(csp, "script-src 'self';") ||
		strings.Contains(csp, "script-src 'self' 'unsafe-inline'") {
		t.Errorf("CSP script-src masih longgar: %s", csp)
	}
	// Temuan pentest L1: direktori static/uploads tidak di-listing.
	h := testMux(t)
	for _, path := range []string{"/static/", "/static/js/", "/uploads/", "/uploads/2026/"} {
		if rec := get(t, h, path); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s status %d, mau 404 (tanpa directory listing)", path, rec.Code)
		}
	}
	if rec := get(t, h, "/static/js/app.js"); rec.Code != http.StatusOK {
		t.Errorf("GET file static status %d, mau 200", rec.Code)
	}
}

func TestFrontendBeritaDanPencarian(t *testing.T) {
	h := testMux(t)
	home := get(t, h, "/").Body.String()
	for _, want := range []string{"Sorotan", "Terbaru", "/kategori/umum/", "Cari artikel", "RSS Feed", "Sitemap"} {
		if !strings.Contains(home, want) {
			t.Errorf("homepage tidak berisi %q", want)
		}
	}
	for _, banned := range []string{"Tutorial HP", "Berita Indonesia", "CPNS 2026", "Tentang Kami", "Kebijakan Privasi", "Disclaimer", "Cari tutorial"} {
		if strings.Contains(home, banned) {
			t.Errorf("homepage fresh generik masih berisi %q", banned)
		}
	}
	post := get(t, h, "/halo-dari-jugoblog/")
	if post.Code != http.StatusOK {
		t.Fatalf("GET artikel status %d", post.Code)
	}
	for _, want := range []string{"Bagikan:", "wa.me", "Artikel Terkait", "Beranda"} {
		if !strings.Contains(post.Body.String(), want) {
			t.Errorf("halaman artikel tidak berisi %q", want)
		}
	}
	rec := get(t, h, "/cari/?q=routing")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "routing-slug-di-go-tanpa-framework") {
		t.Errorf("pencarian routing gagal: status %d", rec.Code)
	}
	rec = get(t, h, "/cari/?q=zzzngawurzzz")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Tidak ada artikel") {
		t.Errorf("pencarian kosong gagal: status %d", rec.Code)
	}
	if rec := get(t, h, "/cari"); rec.Code != http.StatusOK {
		t.Errorf("GET /cari status %d, mau 200", rec.Code)
	}
}

func TestAdminLTEAssetsDanLogin(t *testing.T) {
	h := testMux(t)
	rec := get(t, h, "/static/adminlte/css/adminlte.min.css")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "AdminLTE v3.2.0") {
		t.Errorf("CSS AdminLTE tidak tersaji: status %d", rec.Code)
	}
	for _, path := range []string{
		"/static/adminlte/js/adminlte.min.js",
		"/static/adminlte/js/jquery.min.js",
		"/static/adminlte/js/bootstrap.bundle.min.js",
		"/static/css/app.css", "/static/js/app.js",
	} {
		if rec := get(t, h, path); rec.Code != http.StatusOK {
			t.Errorf("GET %s status %d, mau 200", path, rec.Code)
		}
	}
	login := get(t, h, "/admin/login")
	if login.Code != http.StatusOK ||
		!strings.Contains(login.Body.String(), "/static/adminlte/css/adminlte.min.css") {
		t.Errorf("login tidak memakai AdminLTE: status %d", login.Code)
	}
}

func TestBelumTerinstallRedirectKeInstaller(t *testing.T) {
	v, err := views.New()
	if err != nil {
		t.Fatal(err)
	}
	app := controllers.NewHomeController(v)
	app.SetInstalled(false)
	h := routes.New(app)
	for _, path := range []string{"/", "/admin/", "/admin/login", "/halo-dari-jugoblog/"} {
		rec := get(t, h, path)
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/install/" {
			t.Errorf("GET %s belum terinstall = %d %q, mau redirect /install/", path, rec.Code, rec.Header().Get("Location"))
		}
	}
	if rec := get(t, h, "/install/"); rec.Code != http.StatusOK {
		t.Errorf("GET /install/ = %d, mau 200", rec.Code)
	}
	if rec := get(t, h, "/healthz"); rec.Code != http.StatusOK {
		t.Errorf("GET /healthz = %d, mau 200", rec.Code)
	}
}

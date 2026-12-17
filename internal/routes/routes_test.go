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
	for _, want := range []string{"Halo dari JuGoBlog", "Kategori: Pemrograman"} {
		if !strings.Contains(body, want) {
			t.Errorf("halaman artikel tidak berisi %q", want)
		}
	}
}

func TestSlugTakDikenal404(t *testing.T) {
	h := testMux(t)
	for _, path := range []string{
		"/slug-ngawur/", "/draft-yang-belum-terbit/",
		"/kategori/", "/admin/", "/tidak/ada/jalurnya",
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

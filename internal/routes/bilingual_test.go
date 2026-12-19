package routes_test

import (
	"net/http"
	"strings"
	"testing"
)

// Bilingual dummy: homepage id tidak memuat artikel en dan sebaliknya,
// artikel berpasangan punya hreflang + pengalih, tanpa pasangan tidak.
func TestBilingualDummy(t *testing.T) {
	h := testMux(t)

	home := get(t, h, "/").Body.String()
	if strings.Contains(home, "hello-from-jugoblog") {
		t.Error("homepage id memuat artikel en")
	}
	en := get(t, h, "/en/")
	if en.Code != http.StatusOK {
		t.Fatalf("GET /en/ status %d, mau 200", en.Code)
	}
	enBody := en.Body.String()
	for _, want := range []string{
		`<html lang="en">`, "Hello from JuGoBlog", `href="/en/hello-from-jugoblog/"`,
		">Home</a>", "Latest", `hreflang="en"`, `hreflang="x-default"`,
	} {
		if !strings.Contains(enBody, want) {
			t.Errorf("/en/ tidak berisi %q", want)
		}
	}
	if strings.Contains(enBody, "routing-slug-di-go") {
		t.Error("homepage en memuat artikel id tanpa terjemahan")
	}

	post := get(t, h, "/halo-dari-jugoblog/").Body.String()
	for _, want := range []string{
		`hreflang="id"`, `hreflang="en"`, `hreflang="x-default"`,
		`href="/en/hello-from-jugoblog/"`,
	} {
		if !strings.Contains(post, want) {
			t.Errorf("artikel id berpasangan tidak berisi %q", want)
		}
	}
	enPost := get(t, h, "/en/hello-from-jugoblog/")
	if enPost.Code != http.StatusOK {
		t.Fatalf("GET /en/hello-from-jugoblog/ status %d", enPost.Code)
	}
	enPostBody := enPost.Body.String()
	for _, want := range []string{
		`<html lang="en">`, `"inLanguage":"en"`, "Share:",
		`href="/halo-dari-jugoblog/"`,
	} {
		if !strings.Contains(enPostBody, want) {
			t.Errorf("artikel en tidak berisi %q", want)
		}
	}

	// Artikel tanpa pasangan: tidak ada hreflang palsu.
	solo := get(t, h, "/routing-slug-di-go-tanpa-framework/").Body.String()
	if strings.Contains(solo, "hreflang=") {
		t.Error("artikel tanpa pasangan mengklaim hreflang")
	}
	// Slug id tidak bocor ke prefix en.
	if rec := get(t, h, "/en/routing-slug-di-go-tanpa-framework/"); rec.Code != http.StatusNotFound {
		t.Errorf("GET slug id di /en/ status %d, mau 404", rec.Code)
	}
	// Arsip + pencarian en hanya artikel en.
	arch := get(t, h, "/en/category/umum/").Body.String()
	if !strings.Contains(arch, "Hello from JuGoBlog") || strings.Contains(arch, "Routing Slug") {
		t.Error("arsip kategori en tidak murni artikel en")
	}
	search := get(t, h, "/en/cari/?q=JuGoBlog").Body.String()
	if !strings.Contains(search, "Hello from JuGoBlog") || strings.Contains(search, "Halo dari JuGoBlog") {
		t.Error("pencarian en tidak murni artikel en")
	}
	// Sitemap memuat URL en + xhtml:link hreflang.
	sm := get(t, h, "/sitemap.xml").Body.String()
	for _, want := range []string{"/en/hello-from-jugoblog/", "xhtml:link", `hreflang="en"`} {
		if !strings.Contains(sm, want) {
			t.Errorf("sitemap tidak berisi %q", want)
		}
	}
}

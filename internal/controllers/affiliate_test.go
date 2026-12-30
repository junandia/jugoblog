package controllers

import (
	"context"
	"strings"
	"testing"
)

// Render publik afiliasi saat fitur OFF (kartu #68): anchor
// /go/... dibuka jadi teks, tanpa disclosure, tautan lain utuh.
// App tanpa Store = setting tidak terbaca = fail-closed mati.
func TestApplyAffiliateRenderingOffHidesLinks(t *testing.T) {
	a := &App{}
	content := `<p>Lihat <a href="/go/produk-uji/" target="_blank">Produk Uji</a> dan ` +
		`<a href="/artikel-lain/">artikel lain</a>.</p>`
	out, disclosure := a.applyAffiliateRendering(context.Background(), "id", content)
	if disclosure != "" {
		t.Errorf("disclosure tampil saat OFF: %q", disclosure)
	}
	if strings.Contains(out, "/go/") || strings.Contains(out, "sponsored") {
		t.Errorf("tautan afiliasi masih tampil saat OFF: %s", out)
	}
	if !strings.Contains(out, "Produk Uji") {
		t.Errorf("teks jangkar hilang saat OFF: %s", out)
	}
	if !strings.Contains(out, `<a href="/artikel-lain/">artikel lain</a>`) {
		t.Errorf("tautan non-afiliasi ikut berubah: %s", out)
	}
}

func TestAffiliateSlugFromHref(t *testing.T) {
	a := &App{}
	cases := map[string]string{
		"/go/produk-1/":                    "produk-1",
		"/go/produk-1":                     "produk-1",
		"/go/Produk-1/?x=1":                "produk-1",
		"/artikel/":                        "",
		"https://toko.contoh/go/produk-1/": "", // host asing bukan shortlink sendiri
		"javascript:alert(1)":              "",
		"":                                 "",
		"/go/":                             "",
		"/go/a/b/":                         "",
	}
	for href, want := range cases {
		if got := a.affiliateSlugFromHref(href); got != want {
			t.Errorf("affiliateSlugFromHref(%q) = %q, mau %q", href, got, want)
		}
	}
}

func TestForceAffiliateRel(t *testing.T) {
	tag := `<a href="/go/x/" rel="nofollow" target="_blank">X</a>`
	out := forceAffiliateRel(tag)
	if !strings.Contains(out, `rel="sponsored nofollow noopener"`) {
		t.Errorf("rel sponsored tidak dipaksakan: %s", out)
	}
	if strings.Count(out, "rel=") != 1 {
		t.Errorf("rel ganda: %s", out)
	}
	if !strings.Contains(out, `target="_blank"`) || !strings.HasSuffix(out, ">X</a>") {
		t.Errorf("atribut/isi lain rusak: %s", out)
	}
}

func TestCsvSafeCell(t *testing.T) {
	for in, want := range map[string]string{
		"=SUM(A1)": "'=SUM(A1)",
		"+cmd":     "'+cmd",
		"@x":       "'@x",
		"normal":   "normal",
		"":         "",
	} {
		if got := csvSafeCell(in); got != want {
			t.Errorf("csvSafeCell(%q) = %q, mau %q", in, got, want)
		}
	}
}

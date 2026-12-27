package seocheck_test

import (
	"strings"
	"testing"

	"github.com/junandia/jugoblog/internal/seocheck"
)

func checkByID(t *testing.T, res seocheck.Result, id string) seocheck.Check {
	t.Helper()
	for _, c := range res.Checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("cek %q tidak ditemukan", id)
	return seocheck.Check{}
}

// perfectInput artikel yang memenuhi semua standar Junandia:
// frasa kunci di judul/slug/meta/awal, meta 120-160, ±850 kata,
// heading rapi + FAQ, alt lengkap, featured image, 2 internal
// link, 1 tautan keluar, slug pendek, kalimat/paragraf pendek.
func perfectInput() seocheck.Input {
	// Kalimat 10 kata; 80 kalimat = 800 kata, dibagi paragraf
	// 5 kalimat (50 kata) supaya keterbacaan lolos.
	sentence := "Langkah ini membantu pembaca memahami proses dengan aman dan cepat. "
	para := "<p>" + strings.Repeat(sentence, 5) + "</p>"
	var b strings.Builder
	b.WriteString("<p>Cara reset HP yang aman bisa dilakukan sendiri di rumah. " +
		strings.Repeat(sentence, 4) + "</p>")
	b.WriteString("<h2>Persiapan Sebelum Reset</h2>")
	for i := 0; i < 5; i++ {
		b.WriteString(para)
	}
	b.WriteString(`<p>Baca juga <a href="/cara-backup-data/">panduan backup data</a> dan ` +
		`<a href="https://junandia.my.id/tips-android/">tips Android</a> kami. ` +
		`Sumber resmi ada di <a href="https://support.google.com/">pusat bantuan Google</a>.</p>`)
	b.WriteString(`<img src="/uploads/reset.jpg" alt="Ilustrasi cara reset HP">`)
	b.WriteString("<h2>Langkah Reset</h2><h3>Reset Lewat Pengaturan</h3>")
	for i := 0; i < 6; i++ {
		b.WriteString(para)
	}
	b.WriteString("<h2>FAQ</h2>")
	b.WriteString("<p>Apakah data hilang? Ya, jadi backup dulu sebelum reset.</p>")
	for i := 0; i < 4; i++ {
		b.WriteString(para)
	}
	meta := "Cara reset HP yang aman tanpa kehilangan data penting. " +
		"Ikuti langkah persiapan, backup, dan reset pabrik berikut ini dengan mudah."
	return seocheck.Input{
		Title:           "Cara Reset HP yang Aman Tanpa Kehilangan Data",
		Slug:            "cara-reset-hp",
		MetaDescription: meta,
		FocusKeyword:    "cara reset HP",
		ContentHTML:     b.String(),
		FeaturedImage:   true,
		FeaturedAlt:     "Thumbnail cara reset HP",
		SiteHost:        "junandia.my.id",
	}
}

func TestArtikelSempurnaSkor100(t *testing.T) {
	res := seocheck.Analyze(perfectInput())
	if res.Max != 100 {
		t.Fatalf("Max=%d, mau 100", res.Max)
	}
	totalMax := 0
	for _, c := range res.Checks {
		totalMax += c.Max
		if c.Status != "pass" {
			t.Errorf("cek %s status=%s (%s), mau pass", c.ID, c.Status, c.Detail)
		}
	}
	if totalMax != 100 {
		t.Errorf("total bobot cek=%d, mau tepat 100", totalMax)
	}
	if res.Score != 100 {
		t.Errorf("Score=%d, mau 100", res.Score)
	}
}

func TestArtikelKosongSkorRendah(t *testing.T) {
	res := seocheck.Analyze(seocheck.Input{})
	if res.Score > 10 {
		t.Errorf("artikel kosong Score=%d, mau <=10", res.Score)
	}
	for _, id := range []string{"keyword", "keyword_title", "word_count",
		"headings", "featured_image", "internal_links", "meta_length"} {
		if c := checkByID(t, res, id); c.Status != "fail" || c.Points != 0 {
			t.Errorf("cek %s = %s/%d poin, mau fail/0", id, c.Status, c.Points)
		}
	}
	// FAQ dan tautan keluar sifatnya saran (warn), bukan fail.
	for _, id := range []string{"faq", "external_links"} {
		if c := checkByID(t, res, id); c.Status != "warn" {
			t.Errorf("cek %s status=%s, mau warn", id, c.Status)
		}
	}
}

func TestJumlahKataBertahapBukanBlokir(t *testing.T) {
	mk := func(n int) seocheck.Input {
		return seocheck.Input{Title: "Judul", ContentHTML: "<p>" +
			strings.Repeat("kata ", n) + "</p>"}
	}
	cases := []struct {
		words  int
		status string
		points int
	}{
		{100, "fail", 0}, {350, "warn", 4}, {600, "warn", 7},
		{800, "pass", 12}, {1000, "pass", 12}, {1500, "warn", 9},
	}
	for _, tc := range cases {
		c := checkByID(t, seocheck.Analyze(mk(tc.words)), "word_count")
		if c.Status != tc.status || c.Points != tc.points {
			t.Errorf("%d kata: %s/%d, mau %s/%d", tc.words, c.Status, c.Points, tc.status, tc.points)
		}
	}
}

func TestMetaFallbackExcerptDanJudulFallback(t *testing.T) {
	in := perfectInput()
	in.MetaTitle = "" // judul artikel yang dipakai
	in.MetaDescription = ""
	in.Excerpt = in.MetaDescription
	in.Excerpt = "Cara reset HP yang aman tanpa kehilangan data penting. " +
		"Ikuti langkah persiapan, backup, dan reset pabrik berikut ini dengan mudah."
	res := seocheck.Analyze(in)
	if c := checkByID(t, res, "meta_length"); c.Status != "pass" {
		t.Errorf("meta dari excerpt: %s (%s)", c.Status, c.Detail)
	}
	if c := checkByID(t, res, "keyword_meta"); c.Status != "pass" {
		t.Errorf("keyword di excerpt: %s", c.Status)
	}
	// Slug kosong dibuat dari judul.
	in.Slug = ""
	res = seocheck.Analyze(in)
	if c := checkByID(t, res, "keyword_slug"); c.Status != "pass" {
		t.Errorf("keyword di slug turunan judul: %s (%s)", c.Status, c.Detail)
	}
}

func TestHeadingUrutanLoncat(t *testing.T) {
	in := seocheck.Input{Title: "Judul Artikel Panjang Sekali",
		ContentHTML: "<h3>Sub Dulu</h3><p>isi</p><h2>Baru Induk</h2><p>isi</p>"}
	c := checkByID(t, seocheck.Analyze(in), "headings")
	if c.Status != "warn" {
		t.Errorf("H3 sebelum H2: status=%s, mau warn (%s)", c.Status, c.Detail)
	}
	in.ContentHTML = "<h2>Satu</h2><p>isi</p>"
	c = checkByID(t, seocheck.Analyze(in), "headings")
	if c.Status != "warn" || c.Points != 5 {
		t.Errorf("1 H2: %s/%d, mau warn/5", c.Status, c.Points)
	}
}

func TestAltGambarDanFeatured(t *testing.T) {
	in := perfectInput()
	in.ContentHTML += `<img src="/uploads/a.jpg"><img src="/uploads/b.jpg" alt="">`
	c := checkByID(t, seocheck.Analyze(in), "image_alt")
	if c.Status != "fail" || !strings.Contains(c.Detail, "2 dari") {
		t.Errorf("gambar tanpa alt: %s (%s)", c.Status, c.Detail)
	}
	in = perfectInput()
	in.FeaturedAlt = ""
	c = checkByID(t, seocheck.Analyze(in), "image_alt")
	if c.Status != "warn" {
		t.Errorf("featured tanpa alt: %s, mau warn", c.Status)
	}
	in.FeaturedImage = false
	res := seocheck.Analyze(in)
	if c := checkByID(t, res, "featured_image"); c.Status != "fail" {
		t.Errorf("tanpa featured: %s, mau fail", c.Status)
	}
}

func TestHitungTautanInternalKeluar(t *testing.T) {
	in := seocheck.Input{
		Title: "Judul", Slug: "artikel-ini", SiteHost: "junandia.my.id",
		ContentHTML: `<p><a href="/artikel-lain/">relatif</a>
			<a href="/artikel-ini/">diri sendiri, tidak dihitung</a>
			<a href="https://www.junandia.my.id/artikel-ketiga/">absolut sendiri</a>
			<a href="https://example.com/sumber">keluar</a>
			<a href="#bagian">anchor</a> <a href="mailto:a@b.c">email</a></p>`,
	}
	res := seocheck.Analyze(in)
	if c := checkByID(t, res, "internal_links"); c.Status != "pass" ||
		!strings.Contains(c.Detail, "2 internal") {
		t.Errorf("internal: %s (%s), mau pass 2", c.Status, c.Detail)
	}
	if c := checkByID(t, res, "external_links"); c.Status != "pass" {
		t.Errorf("eksternal: %s (%s)", c.Status, c.Detail)
	}
	// Tanpa SiteHost, link absolut ke junandia.my.id = tautan keluar.
	in.SiteHost = ""
	res = seocheck.Analyze(in)
	if c := checkByID(t, res, "internal_links"); c.Status != "warn" {
		t.Errorf("tanpa SiteHost internal: %s (%s), mau warn (1)", c.Status, c.Detail)
	}
}

func TestKeterbacaanKalimatPanjang(t *testing.T) {
	long := strings.Repeat("kata ", 60) + ". "
	in := seocheck.Input{Title: "Judul",
		ContentHTML: "<p>" + strings.Repeat(long, 3) + "</p>"}
	c := checkByID(t, seocheck.Analyze(in), "readability")
	if c.Status == "pass" {
		t.Errorf("kalimat 60 kata tidak boleh pass: %s", c.Detail)
	}
}

func TestSlugPanjang(t *testing.T) {
	in := seocheck.Input{Title: "Judul",
		Slug: "ini-slug-yang-sangat-panjang-sekali-melebihi-batas-ideal-untuk-seo-artikel"}
	c := checkByID(t, seocheck.Analyze(in), "slug_length")
	if c.Status == "pass" {
		t.Errorf("slug panjang tidak boleh pass: %s", c.Detail)
	}
}

// Thumbnail YouTube lite dekoratif (alt kosong disengaja di tombol
// ber-aria-label) tidak boleh membuat cek alt gagal; kalau gagal,
// artikel berblok YouTube tidak akan lolos gerbang pra-terbit #61.
func TestThumbnailYouTubeLiteTidakGagalAlt(t *testing.T) {
	in := perfectInput()
	in.ContentHTML += `<figure class="jb-youtube" data-youtube-id="dQw4w9WgXcQ">` +
		`<button type="button" class="jb-yt-play" aria-label="Putar video YouTube">` +
		`<img class="jb-yt-thumb" src="https://i.ytimg.com/vi/dQw4w9WgXcQ/hqdefault.jpg" alt="" loading="lazy" width="480" height="360">` +
		`</button></figure>`
	if c := checkByID(t, seocheck.Analyze(in), "image_alt"); c.Status != "pass" {
		t.Errorf("alt dengan thumbnail YouTube lite: %s (%s), mau pass", c.Status, c.Detail)
	}
}

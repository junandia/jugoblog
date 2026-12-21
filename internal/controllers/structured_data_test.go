package controllers

import (
	"encoding/json"
	"encoding/xml"
	"html/template"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/models"
)

func ldTestApp(noIndex bool) *App {
	return &App{Cfg: config.Config{
		SiteURL: "https://contoh.test", SiteTitle: "Blog Contoh",
		SiteDescription: "Deskripsi blog contoh", Language: "id",
		NoIndex: noIndex,
	}}
}

// parseLD mem-parse tiap script JSON-LD; gagal bila bukan JSON valid.
func parseLD(t *testing.T, scripts []template.JS) []map[string]any {
	t.Helper()
	if len(scripts) == 0 {
		t.Fatal("tidak ada script JSON-LD")
	}
	var out []map[string]any
	for _, s := range scripts {
		var m map[string]any
		if err := json.Unmarshal([]byte(s), &m); err != nil {
			t.Fatalf("JSON-LD tidak valid: %v\n%s", err, s)
		}
		if m["@context"] != "https://schema.org" {
			t.Errorf("@context = %v", m["@context"])
		}
		out = append(out, m)
	}
	return out
}

func ldByType(objs []map[string]any, typ string) map[string]any {
	for _, o := range objs {
		if o["@type"] == typ {
			return o
		}
	}
	return nil
}

func TestHomeJSONLDWebSiteSearchAction(t *testing.T) {
	objs := parseLD(t, ldTestApp(false).homeJSONLD())
	site := ldByType(objs, "WebSite")
	if site == nil {
		t.Fatalf("WebSite tidak ada: %v", objs)
	}
	if site["name"] != "Blog Contoh" || site["url"] != "https://contoh.test/" ||
		site["description"] != "Deskripsi blog contoh" {
		t.Errorf("field WebSite salah: %v", site)
	}
	pub, _ := site["publisher"].(map[string]any)
	if pub["@type"] != "Organization" || pub["name"] != "Blog Contoh" ||
		pub["url"] != "https://contoh.test/" {
		t.Errorf("publisher Organization salah: %v", pub)
	}
	action, _ := site["potentialAction"].(map[string]any)
	if action["@type"] != "SearchAction" {
		t.Fatalf("potentialAction bukan SearchAction: %v", action)
	}
	target, _ := action["target"].(map[string]any)
	if target["urlTemplate"] != "https://contoh.test/cari/?q={search_term_string}" {
		t.Errorf("urlTemplate = %v", target["urlTemplate"])
	}
	if action["query-input"] != "required name=search_term_string" {
		t.Errorf("query-input = %v", action["query-input"])
	}
}

func contohPost() models.Post {
	return models.Post{
		Type: "post", Title: "Cara Membuat Blog", Slug: "cara-membuat-blog",
		Excerpt: "Panduan singkat.", Status: "published",
		AuthorName: "Penulis Contoh", AuthorSlug: "penulis-contoh",
		CategorySlug: "tutorial", CategoryName: "Tutorial",
		FeaturedImageURL: "/uploads/blog.jpg", FeaturedImageAlt: "Ilustrasi blog",
		FocusKeyword: "membuat blog",
		Tags:         []models.Tag{{Slug: "golang", Name: "Golang"}, {Slug: "blog", Name: "Blog"}},
		PublishedAt:  time.Date(2026, 12, 18, 9, 0, 0, 0, models.Jakarta),
		UpdatedAt:    time.Date(2026, 12, 18, 10, 30, 0, 0, models.Jakarta),
		ContentHTML:  "<p>Isi artikel.</p>",
	}
}

func TestArtikelJSONLDBlogPostingBreadcrumb(t *testing.T) {
	app := ldTestApp(false)
	post := contohPost()
	objs := parseLD(t, app.postJSONLD(post, "https://contoh.test/cara-membuat-blog/", "Panduan singkat."))
	bp := ldByType(objs, "BlogPosting")
	if bp == nil {
		t.Fatalf("BlogPosting tidak ada: %v", objs)
	}
	for field, want := range map[string]string{
		"headline": "Cara Membuat Blog", "description": "Panduan singkat.",
		"image":          "https://contoh.test/uploads/blog.jpg",
		"datePublished":  "2026-12-18T09:00:00+07:00",
		"dateModified":   "2026-12-18T10:30:00+07:00",
		"articleSection": "Tutorial", "inLanguage": "id",
		"keywords": "membuat blog, Golang, Blog",
	} {
		if bp[field] != want {
			t.Errorf("%s = %v, mau %q", field, bp[field], want)
		}
	}
	author, _ := bp["author"].(map[string]any)
	if author["@type"] != "Person" || author["name"] != "Penulis Contoh" ||
		author["url"] != "https://contoh.test/author/penulis-contoh/" {
		t.Errorf("author salah: %v", author)
	}
	pub, _ := bp["publisher"].(map[string]any)
	if pub["@type"] != "Organization" || pub["name"] != "Blog Contoh" {
		t.Errorf("publisher salah: %v", pub)
	}
	main, _ := bp["mainEntityOfPage"].(map[string]any)
	if main["@id"] != "https://contoh.test/cara-membuat-blog/" {
		t.Errorf("mainEntityOfPage salah: %v", main)
	}
	bc := ldByType(objs, "BreadcrumbList")
	if bc == nil {
		t.Fatal("BreadcrumbList tidak ada")
	}
	items, _ := bc["itemListElement"].([]any)
	if len(items) != 3 {
		t.Fatalf("breadcrumb %d item, mau 3 (Beranda>Kategori>Judul)", len(items))
	}
	wantItems := [][2]string{
		{"Beranda", "https://contoh.test/"},
		{"Tutorial", "https://contoh.test/kategori/tutorial/"},
		{"Cara Membuat Blog", "https://contoh.test/cara-membuat-blog/"},
	}
	for i, w := range wantItems {
		item, _ := items[i].(map[string]any)
		if item["name"] != w[0] || item["item"] != w[1] || item["position"] != float64(i+1) {
			t.Errorf("breadcrumb[%d] = %v, mau %v posisi %d", i, item, w, i+1)
		}
	}
	if ldByType(objs, "FAQPage") != nil {
		t.Error("artikel tanpa pola FAQ tidak boleh punya FAQPage")
	}
}

func TestHalamanJSONLDWebPage(t *testing.T) {
	post := contohPost()
	post.Type = "page"
	post.Title = "Tentang Kami"
	post.Slug = "tentang"
	objs := parseLD(t, ldTestApp(false).postJSONLD(post, "https://contoh.test/tentang/", "Tentang."))
	if ldByType(objs, "WebPage") == nil {
		t.Errorf("WebPage tidak ada: %v", objs)
	}
	if ldByType(objs, "BlogPosting") != nil {
		t.Error("halaman tidak boleh BlogPosting")
	}
	bc := ldByType(objs, "BreadcrumbList")
	items, _ := bc["itemListElement"].([]any)
	if len(items) != 2 {
		t.Errorf("breadcrumb halaman %d item, mau 2", len(items))
	}
}

func TestArsipJSONLDCollectionPage(t *testing.T) {
	objs := parseLD(t, ldTestApp(false).archiveJSONLD("Tutorial",
		"https://contoh.test/kategori/tutorial/", "Arsip kategori Tutorial."))
	cp := ldByType(objs, "CollectionPage")
	if cp == nil || cp["name"] != "Tutorial" ||
		cp["url"] != "https://contoh.test/kategori/tutorial/" {
		t.Errorf("CollectionPage salah: %v", cp)
	}
	if ldByType(objs, "BreadcrumbList") == nil {
		t.Error("breadcrumb arsip tidak ada")
	}
}

func TestJSONLDEscapesScriptBerbahaya(t *testing.T) {
	post := contohPost()
	post.Title = `Judul </script><script>alert(1)</script> & "kutip"`
	scripts := ldTestApp(false).postJSONLD(post, "https://contoh.test/x/", "desc </script>")
	for _, s := range scripts {
		if strings.Contains(string(s), "</script>") || strings.Contains(string(s), "<script") {
			t.Fatalf("JSON-LD mengandung tag script mentah: %s", s)
		}
	}
	objs := parseLD(t, scripts) // tetap JSON valid & nilai utuh
	if got := ldByType(objs, "BlogPosting")["headline"]; got != post.Title {
		t.Errorf("headline hasil parse = %v, mau utuh %q", got, post.Title)
	}
}

func TestDeteksiFAQPositif(t *testing.T) {
	content := `<p>Pembuka.</p>
<h2>Apa itu JuGoBlog?</h2><p>JuGoBlog adalah <strong>CMS blog</strong> dari Golang.</p>
<h2>Apakah gratis?</h2><p>Ya, gratis &amp; terbuka.</p><p>Detail lain di dokumentasi.</p>
<h2>Kesimpulan</h2><p>Penutup.</p>`
	faq, ok := detectFAQ(content)
	if !ok {
		t.Fatal("pola FAQ jelas harus terdeteksi")
	}
	if len(faq.MainEntity) != 2 {
		t.Fatalf("FAQ %d pasangan, mau 2", len(faq.MainEntity))
	}
	if faq.MainEntity[0].Name != "Apa itu JuGoBlog?" ||
		faq.MainEntity[0].AcceptedAnswer.Text != "JuGoBlog adalah CMS blog dari Golang." {
		t.Errorf("pasangan 1 salah: %+v", faq.MainEntity[0])
	}
	if faq.MainEntity[1].AcceptedAnswer.Text != "Ya, gratis & terbuka. Detail lain di dokumentasi." {
		t.Errorf("jawaban 2 salah: %q", faq.MainEntity[1].AcceptedAnswer.Text)
	}
}

func TestDeteksiFAQSectionTanyaJawab(t *testing.T) {
	content := `<h2>Tanya Jawab</h2>
<h3>Bagaimana cara install</h3><p>Jalankan wizard /install/.</p>
<h3>Apakah perlu database</h3><p>Perlu MariaDB.</p>
<h2>Bab Berikutnya</h2><h3>Sub bab biasa</h3><p>Bukan FAQ.</p>`
	faq, ok := detectFAQ(content)
	if !ok || len(faq.MainEntity) != 2 {
		t.Fatalf("section Tanya Jawab: ok=%v n=%d", ok, len(faq.MainEntity))
	}
}

func TestDeteksiFAQNegatif(t *testing.T) {
	cases := map[string]string{
		"tanpa heading tanya":   `<h2>Pendahuluan</h2><p>Isi.</p><h2>Kesimpulan</h2><p>Isi.</p>`,
		"satu pertanyaan saja":  `<h2>Apa itu X?</h2><p>Jawaban.</p><h2>Kesimpulan</h2><p>Isi.</p>`,
		"tanya tanpa paragraf":  `<h2>Apa itu X?</h2><ul><li>satu</li></ul><h2>Kenapa Y?</h2><ul><li>dua</li></ul>`,
		"heading tanya di teks": `<p>Apakah ini FAQ? Bukan, ini paragraf biasa.</p><p>Benarkah? Ya.</p>`,
		"kosong":                ``,
	}
	for name, content := range cases {
		if _, ok := detectFAQ(content); ok {
			t.Errorf("%s: tidak boleh terdeteksi FAQ", name)
		}
	}
}

func TestSitemapGambarXMLNamespace(t *testing.T) {
	app := ldTestApp(false)
	post := contohPost()
	post.ContentHTML = `<p>Isi <img src="/uploads/isi-1.jpg" alt="Gambar isi">
	<img src="uploads/relatif.jpg">
	<img src="https://cdn.contoh.test/luar.png" alt='Luar'>
	<img src="/uploads/blog.jpg" alt="duplikat featured">
	<img src="data:image/png;base64,AAAA" alt="data uri"></p>`
	images := app.postImages(post)
	wantLocs := []string{
		"https://contoh.test/uploads/blog.jpg",
		"https://contoh.test/uploads/isi-1.jpg",
		"https://contoh.test/cara-membuat-blog/uploads/relatif.jpg",
		"https://cdn.contoh.test/luar.png",
	}
	if len(images) != len(wantLocs) {
		t.Fatalf("gambar %d, mau %d: %+v", len(images), len(wantLocs), images)
	}
	for i, want := range wantLocs {
		if images[i].Loc != want {
			t.Errorf("gambar[%d] = %s, mau %s", i, images[i].Loc, want)
		}
	}
	if images[0].Title != "Ilustrasi blog" || images[0].Caption != "Ilustrasi blog" {
		t.Errorf("title/caption featured dari alt: %+v", images[0])
	}

	// Marshal lalu parse ulang dengan namespace image yang benar.
	set := imageSitemapURLSet{
		Xmlns:      "http://www.sitemaps.org/schemas/sitemap/0.9",
		XmlnsImage: "http://www.google.com/schemas/sitemap-image/1.1",
		URLs:       []imageSitemapURL{{Loc: "https://contoh.test/cara-membuat-blog/", Images: images}},
	}
	raw, err := xml.Marshal(set)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `xmlns:image="http://www.google.com/schemas/sitemap-image/1.1"`) ||
		!strings.Contains(string(raw), "<image:image>") ||
		!strings.Contains(string(raw), "<image:loc>https://contoh.test/uploads/blog.jpg</image:loc>") {
		t.Fatalf("XML sitemap gambar salah:\n%s", raw)
	}
	var parsed struct {
		XMLName xml.Name `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
		URLs    []struct {
			Loc    string `xml:"loc"`
			Images []struct {
				Loc   string `xml:"http://www.google.com/schemas/sitemap-image/1.1 loc"`
				Title string `xml:"http://www.google.com/schemas/sitemap-image/1.1 title"`
			} `xml:"http://www.google.com/schemas/sitemap-image/1.1 image"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("parse sitemap gambar: %v", err)
	}
	if len(parsed.URLs) != 1 || len(parsed.URLs[0].Images) != len(wantLocs) ||
		parsed.URLs[0].Images[0].Title != "Ilustrasi blog" {
		t.Errorf("hasil parse salah: %+v", parsed)
	}
}

func TestRobotsDuaSitemapDanNoIndex(t *testing.T) {
	rec := httptest.NewRecorder()
	ldTestApp(false).Robots(rec, httptest.NewRequest(http.MethodGet, "/robots.txt", nil))
	body := rec.Body.String()
	for _, want := range []string{
		"Sitemap: https://contoh.test/sitemap.xml\n",
		"Sitemap: https://contoh.test/sitemap-images.xml\n",
		"Sitemap: https://contoh.test/sitemap-news.xml\n",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("robots normal tidak berisi %q:\n%s", want, body)
		}
	}

	rec = httptest.NewRecorder()
	ldTestApp(true).Robots(rec, httptest.NewRequest(http.MethodGet, "/robots.txt", nil))
	if rec.Body.String() != "User-agent: *\nDisallow: /\n" {
		t.Errorf("robots noindex harus persis Disallow: /, dapat:\n%s", rec.Body.String())
	}
}

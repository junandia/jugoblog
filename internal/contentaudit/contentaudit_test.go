package contentaudit

import (
	"fmt"
	"strings"
	"testing"
)

// healthyContent isi >=800 kata unik per seed + FAQ + internal link.
func healthyContent(seed string, links ...string) string {
	var b strings.Builder
	for i := 0; i < 160; i++ {
		fmt.Fprintf(&b, "<p>%s kalimat nomor %d membahas langkah praktis yang berbeda.</p>", seed, i)
	}
	b.WriteString("<h2>FAQ</h2><h3>Apakah aman?</h3><p>Aman bila mengikuti langkah di atas.</p>")
	for _, l := range links {
		fmt.Fprintf(&b, `<p>Baca juga <a href="%s">artikel terkait</a>.</p>`, l)
	}
	return b.String()
}

func healthy(id int64, slug, title, seed string, links ...string) Article {
	return Article{
		ID: id, Title: title, Slug: slug, Language: "id",
		MetaTitle: title + " | Panduan", MetaDescription: "Meta unik untuk " + slug,
		ContentHTML:   healthyContent(seed, links...),
		FeaturedImage: true, FeaturedAlt: "Ilustrasi " + slug,
		URLPath: "/" + slug + "/",
	}
}

func find(t *testing.T, rep Report, slug string) Result {
	t.Helper()
	for _, r := range rep.Results {
		if r.Article.Slug == slug {
			return r
		}
	}
	t.Fatalf("artikel %s tidak ada di laporan", slug)
	return Result{}
}

func TestArtikelSehatSkorPenuh(t *testing.T) {
	rep := Analyze([]Article{
		healthy(1, "cara-backup-hp", "Cara Backup Data HP", "backup", "/cara-reset-hp/", "/cara-pindah-data/"),
		healthy(2, "cara-reset-hp", "Cara Reset HP Pabrik", "reset", "/cara-backup-hp/", "/cara-pindah-data/"),
		healthy(3, "cara-pindah-data", "Memindahkan Data ke HP Baru", "pindah", "/cara-backup-hp/", "/cara-reset-hp/"),
	}, "contoh.test")
	if rep.Summary.TotalArticles != 3 || rep.Summary.Healthy != 3 || rep.Summary.AverageScore != 100 {
		t.Fatalf("ringkasan = %+v, mau 3 sehat skor 100", rep.Summary)
	}
	for _, r := range rep.Results {
		if len(r.Issues) != 0 || r.Score != 100 || r.InboundLinks != 2 || r.OutboundLinks != 2 {
			t.Errorf("%s: skor=%d masalah=%v in=%d out=%d", r.Article.Slug, r.Score, r.Issues, r.InboundLinks, r.OutboundLinks)
		}
	}
}

func TestArtikelBermasalahTerdeteksiSemua(t *testing.T) {
	bad := Article{
		ID: 1, Title: "Tips Singkat", Slug: "tips-singkat", Language: "id",
		ContentHTML: `<p>Isi sangat pendek.</p><img src="/uploads/a.jpg"><img src="/uploads/b.jpg" alt="">`,
		URLPath:     "/tips-singkat/",
	}
	other := healthy(2, "artikel-lain", "Artikel Lain yang Sehat", "lain", "/tips-singkat/", "/artikel-ketiga/")
	third := healthy(3, "artikel-ketiga", "Artikel Ketiga Berbeda", "ketiga", "/artikel-lain/", "/tips-singkat/")
	rep := Analyze([]Article{bad, other, third}, "")
	r := find(t, rep, "tips-singkat")
	for _, want := range []string{
		IssueThinContent, IssueNoFeaturedImage, IssueNoMetaDescription,
		IssueNoFAQ, IssueNoInternalLinks, IssueMissingImageAlt,
	} {
		if !r.HasIssue(want) {
			t.Errorf("masalah %s tidak terdeteksi; dapat %v", want, r.Issues)
		}
	}
	if r.HasIssue(IssueOrphan) {
		t.Errorf("tips-singkat punya link masuk, tidak boleh yatim")
	}
	if r.Score >= 50 {
		t.Errorf("skor artikel bermasalah = %d, mau < 50", r.Score)
	}
	// Ringkasan per jenis menghitung artikel terdampak.
	for _, ic := range rep.Summary.ByIssue {
		if ic.Type == IssueThinContent && ic.Count != 1 {
			t.Errorf("thin_content count=%d mau 1", ic.Count)
		}
	}
}

func TestYatimDanLinkLintasBahasaTidakDihitung(t *testing.T) {
	id := healthy(1, "artikel-id", "Artikel Bahasa Indonesia", "satu", "/en/english-article/", "/artikel-id-dua/")
	id2 := healthy(2, "artikel-id-dua", "Artikel Indonesia Kedua", "dua", "/artikel-id/", "/artikel-id/")
	en := healthy(3, "english-article", "English Article Here", "three", "/artikel-id/", "/artikel-id-dua/")
	en.Language = "en"
	en.URLPath = "/en/english-article/"
	rep := Analyze([]Article{id, id2, en}, "")
	enRes := find(t, rep, "english-article")
	// Link dari ID ke EN dan dari EN ke ID tidak dihitung:
	// EN yatim + tanpa internal link keluar dalam bahasanya.
	if !enRes.HasIssue(IssueOrphan) || !enRes.HasIssue(IssueNoInternalLinks) {
		t.Errorf("EN harus yatim+tanpa internal link, dapat %v", enRes.Issues)
	}
	if enRes.InboundLinks != 0 || enRes.OutboundLinks != 0 {
		t.Errorf("EN in=%d out=%d, mau 0/0", enRes.InboundLinks, enRes.OutboundLinks)
	}
	// Ringkasan dipisah per bahasa.
	if len(rep.Summary.ByLanguage) != 2 {
		t.Fatalf("ByLanguage=%+v mau 2 bahasa", rep.Summary.ByLanguage)
	}
}

func TestDuplikatDanKemiripan(t *testing.T) {
	body := healthyContent("sama", "/judul-sama-dua/", "/judul-sama-satu/")
	a := healthy(1, "judul-sama-satu", "Cara Mengatasi HP Lemot", "x")
	a.ContentHTML = body
	a.MetaDescription = "Meta yang sama persis"
	b := healthy(2, "judul-sama-dua", "Cara Mengatasi HP Lemot", "y")
	b.ContentHTML = body
	b.MetaDescription = "Meta yang sama persis"
	// Judul nyaris sama (bukan persis) + isi berbeda.
	c := healthy(3, "hp-lemot-cepat", "Cara Mengatasi HP Lemot Cepat", "z",
		"/judul-sama-satu/", "/judul-sama-dua/")
	rep := Analyze([]Article{a, b, c}, "")
	for _, slug := range []string{"judul-sama-satu", "judul-sama-dua"} {
		r := find(t, rep, slug)
		for _, want := range []string{IssueDuplicateTitle, IssueDuplicateMeta, IssueSimilarContent} {
			if !r.HasIssue(want) {
				t.Errorf("%s: %s tidak terdeteksi (%v)", slug, want, r.Issues)
			}
		}
		// similar_title boleh muncul karena mirip artikel ketiga,
		// bukan karena pasangan duplikat persisnya.
	}
	if r := find(t, rep, "hp-lemot-cepat"); !r.HasIssue(IssueSimilarTitle) {
		t.Errorf("judul mirip tidak terdeteksi: %v", r.Issues)
	}
}

func TestMetaFallbackExcerptDanAltFeatured(t *testing.T) {
	a := healthy(1, "satu", "Artikel Satu Unik", "satu", "/dua/", "/tiga/")
	a.MetaDescription = ""
	a.Excerpt = "Ringkasan cadangan"
	a.FeaturedAlt = ""
	b := healthy(2, "dua", "Artikel Dua Berbeda", "dua", "/satu/", "/tiga/")
	c := healthy(3, "tiga", "Artikel Tiga Lainnya", "tiga", "/satu/", "/dua/")
	rep := Analyze([]Article{a, b, c}, "")
	r := find(t, rep, "satu")
	if !r.HasIssue(IssueNoMetaDescription) || !r.HasIssue(IssueMissingImageAlt) {
		t.Fatalf("mau meta+alt terdeteksi, dapat %v", r.Issues)
	}
	for _, is := range r.Issues {
		if is.Severity != "warn" {
			t.Errorf("%s severity=%s mau warn (ada fallback/featured saja)", is.Type, is.Severity)
		}
	}
}

func TestLinkAbsolutHostSendiriDanArsipDiabaikan(t *testing.T) {
	a := healthy(1, "satu", "Artikel Satu Unik", "satu",
		"https://contoh.test/dua/", "/kategori/tutorial/", "https://situs-lain.test/tiga/")
	b := healthy(2, "dua", "Artikel Dua Berbeda", "dua", "/satu/", "/tiga/")
	c := healthy(3, "tiga", "Artikel Tiga Lainnya", "tiga", "/satu/", "/dua/")
	rep := Analyze([]Article{a, b, c}, "contoh.test")
	r := find(t, rep, "satu")
	if r.OutboundLinks != 1 || !r.HasIssue(IssueFewInternalLinks) {
		t.Errorf("out=%d masalah=%v, mau 1 + few_internal_links", r.OutboundLinks, r.Issues)
	}
}

func TestKosongDanSatuArtikelTidakYatim(t *testing.T) {
	if rep := Analyze(nil, ""); rep.Summary.TotalArticles != 0 || len(rep.Results) != 0 {
		t.Fatalf("laporan kosong salah: %+v", rep.Summary)
	}
	rep := Analyze([]Article{healthy(1, "sendiri", "Satu-satunya Artikel", "sendiri")}, "")
	if r := rep.Results[0]; r.HasIssue(IssueOrphan) {
		t.Errorf("situs 1 artikel tidak boleh yatim")
	}
}

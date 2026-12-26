package contentaudit

import (
	"fmt"
	"strings"
	"testing"
	"time"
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

func TestFocusKeywordKembarPerBahasa(t *testing.T) {
	a := healthy(1, "satu", "Artikel Satu Unik", "satu", "/dua/", "/tiga/")
	a.FocusKeyword = "Cara Reset HP"
	b := healthy(2, "dua", "Artikel Dua Berbeda", "dua", "/satu/", "/tiga/")
	b.FocusKeyword = "cara reset  hp" // kembar sesudah normalisasi
	c := healthy(3, "tiga", "Artikel Tiga Lainnya", "tiga", "/satu/", "/dua/")
	c.FocusKeyword = "cara backup hp"
	en := healthy(4, "english", "English Article Here", "four", "/en/english-two/", "/en/english-two/")
	en.Language = "en"
	en.URLPath = "/en/english/"
	en.FocusKeyword = "cara reset hp" // sama, tapi bahasa lain: sah
	en2 := healthy(5, "english-two", "Second English Article", "five", "/en/english/", "/en/english/")
	en2.Language = "en"
	en2.URLPath = "/en/english-two/"
	rep := Analyze([]Article{a, b, c, en, en2}, "")
	for _, slug := range []string{"satu", "dua"} {
		if r := find(t, rep, slug); !r.HasIssue(IssueDuplicateFocus) {
			t.Errorf("%s: focus keyword kembar tidak terdeteksi (%v)", slug, r.Issues)
		}
	}
	for _, slug := range []string{"tiga", "english", "english-two"} {
		if r := find(t, rep, slug); r.HasIssue(IssueDuplicateFocus) {
			t.Errorf("%s: tidak boleh kena focus keyword kembar lintas bahasa/unik", slug)
		}
	}
	// Focus keyword kosong tidak pernah dianggap kembar.
	d := healthy(6, "empat", "Artikel Empat", "empat", "/satu/", "/dua/")
	e := healthy(7, "lima", "Artikel Lima", "lima", "/satu/", "/dua/")
	rep = Analyze([]Article{d, e}, "")
	for _, r := range rep.Results {
		if r.HasIssue(IssueDuplicateFocus) {
			t.Errorf("%s: focus keyword kosong dianggap kembar", r.Article.Slug)
		}
	}
}

func TestArtikelBasiEnamBulan(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	mk := func(id int64, slug string, updated time.Time, links ...string) Article {
		a := healthy(id, slug, "Artikel "+slug, slug, links...)
		a.UpdatedAt = updated
		return a
	}
	rep := AnalyzeAt([]Article{
		mk(1, "basi", now.AddDate(0, -6, -1), "/segar/", "/pas/"), // >6 bulan: basi
		mk(2, "segar", now.AddDate(0, -1, 0), "/basi/", "/pas/"),  // 1 bulan: segar
		mk(3, "pas", now.AddDate(0, -6, 0), "/basi/", "/segar/"),  // tepat 6 bulan: belum basi
		mk(4, "tanpa-tanggal", time.Time{}, "/basi/", "/segar/"),  // updated_at tak diketahui
	}, "", now)
	basi := find(t, rep, "basi")
	if !basi.HasIssue(IssueStale) || !basi.Stale {
		t.Errorf("artikel >6 bulan harus basi: %+v", basi.Issues)
	}
	if basi.UpdatedLabel != "25 Jun 2026" {
		t.Errorf("UpdatedLabel=%q mau tanggal updated_at apa adanya", basi.UpdatedLabel)
	}
	for _, slug := range []string{"segar", "pas", "tanpa-tanggal"} {
		if r := find(t, rep, slug); r.HasIssue(IssueStale) || r.Stale {
			t.Errorf("%s tidak boleh basi", slug)
		}
	}
	if r := find(t, rep, "tanpa-tanggal"); r.UpdatedLabel != "" {
		t.Errorf("tanpa updated_at label harus kosong, dapat %q", r.UpdatedLabel)
	}
}

func TestSaranTautanRelevan(t *testing.T) {
	orphan := healthy(1, "yatim", "Cara Reset HP Android", "yatim")
	orphan.CategorySlug = "tutorial"
	orphan.Tags = []string{"hp", "android"}
	sameCat := healthy(2, "reset-pabrik", "Reset Pabrik HP Android", "pabrik", "/sudah/", "/sudah/")
	sameCat.CategorySlug = "tutorial"
	sameCat.Tags = []string{"hp"}
	already := healthy(3, "sudah", "Panduan Backup Data", "backup", "/reset-pabrik/", "/masak/")
	already.CategorySlug = "tutorial"
	unrelated := healthy(4, "masak", "Resep Rendang Sapi", "rendang", "/sudah/", "/reset-pabrik/")
	unrelated.CategorySlug = "kuliner"
	en := healthy(5, "english-reset", "How to Reset Android Phone", "english")
	en.Language = "en"
	en.URLPath = "/en/english-reset/"
	en.CategorySlug = "tutorial"
	en.Tags = []string{"hp", "android"}
	rep := Analyze([]Article{orphan, sameCat, already, unrelated, en}, "")
	r := find(t, rep, "yatim")
	if !r.HasIssue(IssueOrphan) || !r.HasIssue(IssueNoInternalLinks) {
		t.Fatalf("yatim harus yatim+tanpa link keluar: %v", r.Issues)
	}
	// Saran keluar: kategori/tag/judul relevan, bahasa sama saja,
	// yang tak relevan (kuliner) dan EN tidak ditampilkan.
	if len(r.OutboundSuggestions) == 0 || r.OutboundSuggestions[0].TargetID != 2 {
		t.Fatalf("saran keluar teratas harus artikel kategori+tag sama: %+v", r.OutboundSuggestions)
	}
	for _, sg := range r.OutboundSuggestions {
		if sg.SourceID != 1 || sg.TargetID == 4 || sg.TargetID == 5 {
			t.Errorf("saran keluar tidak valid: %+v", sg)
		}
		if sg.Reason == "" || sg.TargetURL == "" {
			t.Errorf("saran keluar tanpa alasan/url: %+v", sg)
		}
	}
	// Saran masuk (yatim): sumber relevan menaut ke artikel ini.
	if len(r.InboundSuggestions) == 0 || r.InboundSuggestions[0].SourceID != 2 ||
		r.InboundSuggestions[0].TargetID != 1 {
		t.Fatalf("saran masuk teratas harus dari artikel relevan ke yatim: %+v", r.InboundSuggestions)
	}
	// Artikel dengan >=2 tautan keluar & tidak yatim: tanpa saran.
	if r2 := find(t, rep, "sudah"); len(r2.OutboundSuggestions) != 0 || len(r2.InboundSuggestions) != 0 {
		t.Errorf("artikel sehat tidak perlu saran: %+v %+v", r2.OutboundSuggestions, r2.InboundSuggestions)
	}
	// Sudah tertaut tidak disarankan ulang: artikel 1 tautan keluar
	// ke reset-pabrik hanya disarankan tujuan lain.
	one := healthy(6, "satu-link", "Cara Reset HP Lanjutan", "satulink", "/reset-pabrik/")
	one.CategorySlug = "tutorial"
	rep = Analyze([]Article{one, sameCat, already}, "")
	for _, sg := range find(t, rep, "satu-link").OutboundSuggestions {
		if sg.TargetID == 2 {
			t.Errorf("tujuan yang sudah tertaut disarankan ulang: %+v", sg)
		}
	}
}

func TestInsertInternalLink(t *testing.T) {
	body := "<p>Isi artikel.</p>\n<p>Penutup.</p>"
	out, inserted := InsertInternalLink(body, "/tujuan/", "Judul <Tujuan> & Lainnya", "id", "")
	if !inserted {
		t.Fatal("sisip pertama harus inserted")
	}
	want := body + "\n" + `<p class="jb-baca-juga"><strong>Baca juga:</strong> <a href="/tujuan/">Judul &lt;Tujuan&gt; &amp; Lainnya</a></p>`
	if out != want {
		t.Errorf("hasil sisip:\n%s\nmau:\n%s", out, want)
	}
	// Klik ulang / tautan sudah ada (varian garis miring & absolut
	// host sendiri): tidak duplikat, isi utuh.
	for _, existing := range []string{
		out,
		`<p>Lihat <a href="/tujuan">tujuan</a>.</p>`,
		`<p>Lihat <a href="https://contoh.test/tujuan/">tujuan</a>.</p>`,
	} {
		again, inserted := InsertInternalLink(existing, "/tujuan/", "Judul Tujuan", "id", "contoh.test")
		if inserted || again != existing {
			t.Errorf("tautan sudah ada tapi disisip ulang: %s", again)
		}
	}
	// Sisip kedua ke tujuan lain: masuk paragraf Baca juga yang
	// sama, bukan paragraf baru.
	out2, inserted := InsertInternalLink(out, "/kedua/", "Artikel Kedua", "id", "")
	if !inserted || strings.Count(out2, "jb-baca-juga") != 1 ||
		!strings.Contains(out2, `&middot; <a href="/kedua/">Artikel Kedua</a></p>`) {
		t.Errorf("sisip kedua salah: %s", out2)
	}
	// EN label + isi kosong.
	en, _ := InsertInternalLink("", "/en/target/", "Target", "en", "")
	if en != `<p class="jb-baca-juga"><strong>Related reading:</strong> <a href="/en/target/">Target</a></p>` {
		t.Errorf("EN kosong salah: %s", en)
	}
}

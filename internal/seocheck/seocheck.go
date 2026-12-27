// Package seocheck menghitung skor SEO artikel (0-100) + daftar cek
// lolos/perlu perbaikan untuk panel SEO checker di editor admin.
//
// Aturan mencerminkan standar artikel Junandia: 800-1000 kata, SEO
// title/meta/slug pendek, FAQ bila cocok, internal link, featured
// image, alt text, heading rapi. Panel editor menampilkan skor
// sebagai saran; gerbang pra-terbit workflow editorial (kartu #61)
// memakai cek berstatus "fail" dari hasil ini untuk menolak
// transisi ke approved/scheduled/published (lihat controllers).
//
// Logika ini murni (tanpa database) supaya bisa diuji unit dan
// dihitung ulang server-side lewat endpoint /admin/seo-check.
// Panel editor menghitung skor yang sama secara live di JavaScript
// lokal (web/static/js/admin.js) dengan bobot dan aturan identik;
// ubah keduanya bersamaan bila aturan berubah.
package seocheck

import (
	"fmt"
	"html"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Input adalah bahan satu artikel yang dinilai. Field kosong berarti
// belum diisi editor; nilai efektif mengikuti perilaku situs
// (meta title kosong = judul, meta description kosong = excerpt,
// slug kosong = dibuat dari judul).
type Input struct {
	Title           string
	MetaTitle       string
	Slug            string
	MetaDescription string
	Excerpt         string
	FocusKeyword    string
	ContentHTML     string
	// FeaturedImage true bila artikel punya featured image
	// (tersimpan, dipilih dari media library, atau baru diupload).
	FeaturedImage bool
	FeaturedAlt   string
	// SiteHost host situs sendiri (mis. "junandia.my.id") untuk
	// membedakan internal link absolut dari tautan keluar.
	// Kosong: hanya link relatif yang dihitung internal.
	SiteHost string
}

// Status satu cek: "pass" lolos, "warn" saran perbaikan (poin
// sebagian / tidak wajib), "fail" perlu diperbaiki.
type Check struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status string `json:"status"`
	Detail string `json:"detail"`
	Points int    `json:"points"`
	Max    int    `json:"max"`
}

// Result hasil penilaian: skor total 0-100 + semua cek berurutan.
type Result struct {
	Score  int     `json:"score"`
	Max    int     `json:"max"`
	Checks []Check `json:"checks"`
}

var (
	tagRe     = regexp.MustCompile(`(?s)<[^>]*>`)
	slugRe    = regexp.MustCompile(`[^a-z0-9]+`)
	headingRe = regexp.MustCompile(`(?is)<h([1-6])(\s[^>]*)?>(.*?)</h[1-6]\s*>`)
	imgRe     = regexp.MustCompile(`(?is)<img\b[^>]*>`)
	altRe     = regexp.MustCompile(`(?is)\balt\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	linkRe    = regexp.MustCompile(`(?is)<a\b[^>]*\bhref\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	paraRe    = regexp.MustCompile(`(?is)<p(\s[^>]*)?>(.*?)</p\s*>`)
	// Pemisah kalimat sederhana Bahasa Indonesia: titik/tanya/seru.
	sentenceRe = regexp.MustCompile(`[.!?…]+`)
)

// plainText membuang tag HTML, mengurai entitas, merapikan spasi.
func plainText(s string) string {
	s = tagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.Join(strings.Fields(s), " ")
}

func words(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Fields(s)
}

func slugify(s string) string {
	return strings.Trim(slugRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "-"), "-")
}

func normalize(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func containsPhrase(text, phrase string) bool {
	if phrase == "" {
		return false
	}
	return strings.Contains(normalize(text), normalize(phrase))
}

func runeLen(s string) int { return utf8.RuneCountInString(strings.TrimSpace(s)) }

// Analyze menilai satu artikel. Bobot total tepat 100:
//
//	frasa kunci ada 4, di judul SEO 8, di slug 4, di meta 4,
//	di awal konten 8, panjang judul SEO 8, meta 120-160 8,
//	jumlah kata 12, heading 8, FAQ 4, alt gambar 6,
//	featured image 6, internal link 8, tautan keluar 4,
//	slug pendek 4, keterbacaan 4.
func Analyze(in Input) Result {
	seoTitle := strings.TrimSpace(in.MetaTitle)
	if seoTitle == "" {
		seoTitle = strings.TrimSpace(in.Title)
	}
	meta := strings.TrimSpace(in.MetaDescription)
	if meta == "" {
		meta = strings.TrimSpace(in.Excerpt)
	}
	slug := strings.TrimSpace(in.Slug)
	if slug == "" {
		slug = slugify(in.Title)
	}
	keyword := strings.TrimSpace(in.FocusKeyword)
	contentText := plainText(in.ContentHTML)
	contentWords := words(contentText)
	wordCount := len(contentWords)

	var checks []Check
	add := func(id, label, status, detail string, points, max int) {
		if points > max {
			points = max
		}
		if points < 0 {
			points = 0
		}
		checks = append(checks, Check{ID: id, Label: label, Status: status,
			Detail: detail, Points: points, Max: max})
	}
	// Cek biner frasa kunci: tanpa frasa kunci semua cek frasa gagal
	// dengan saran yang sama (isi dulu frasa kuncinya).
	keywordCheck := func(id, label string, ok bool, okDetail, failDetail string, max int) {
		switch {
		case keyword == "":
			add(id, label, "fail", "Isi dulu frasa kunci di kolom SEO.", 0, max)
		case ok:
			add(id, label, "pass", okDetail, max, max)
		default:
			add(id, label, "fail", failDetail, 0, max)
		}
	}

	// --- Frasa kunci ---
	if keyword == "" {
		add("keyword", "Frasa kunci diisi", "fail",
			"Isi frasa kunci utama artikel (mis. \"cara reset HP\").", 0, 4)
	} else {
		add("keyword", "Frasa kunci diisi", "pass",
			fmt.Sprintf("Frasa kunci: \"%s\".", keyword), 4, 4)
	}
	keywordCheck("keyword_title", "Frasa kunci di judul SEO",
		containsPhrase(seoTitle, keyword),
		"Frasa kunci ada di judul SEO.",
		"Tambahkan frasa kunci ke judul/meta title, idealnya di awal.", 8)
	kwSlug := slugify(keyword)
	keywordCheck("keyword_slug", "Frasa kunci di slug",
		kwSlug != "" && strings.Contains(slug, kwSlug),
		"Frasa kunci ada di slug.",
		"Slug belum mengandung frasa kunci.", 4)
	keywordCheck("keyword_meta", "Frasa kunci di meta description",
		containsPhrase(meta, keyword),
		"Frasa kunci ada di meta description.",
		"Sisipkan frasa kunci secara alami di meta description.", 4)
	intro := contentText
	if wordCount > 100 {
		intro = strings.Join(contentWords[:100], " ")
	}
	keywordCheck("keyword_intro", "Frasa kunci di awal konten",
		containsPhrase(intro, keyword),
		"Frasa kunci muncul di 100 kata pertama.",
		"Sebut frasa kunci di paragraf pembuka (100 kata pertama).", 8)

	// --- Panjang judul SEO & meta ---
	switch n := runeLen(seoTitle); {
	case n >= 30 && n <= 60:
		add("title_length", "Panjang judul SEO", "pass",
			fmt.Sprintf("%d karakter (ideal 30-60).", n), 8, 8)
	case n >= 20 && n <= 70:
		add("title_length", "Panjang judul SEO", "warn",
			fmt.Sprintf("%d karakter; idealnya 30-60 agar tidak terpotong di Google.", n), 4, 8)
	case n == 0:
		add("title_length", "Panjang judul SEO", "fail", "Judul masih kosong.", 0, 8)
	default:
		add("title_length", "Panjang judul SEO", "fail",
			fmt.Sprintf("%d karakter; idealnya 30-60.", n), 0, 8)
	}
	switch n := runeLen(meta); {
	case n >= 120 && n <= 160:
		add("meta_length", "Meta description 120-160 karakter", "pass",
			fmt.Sprintf("%d karakter.", n), 8, 8)
	case n >= 90 && n <= 180:
		add("meta_length", "Meta description 120-160 karakter", "warn",
			fmt.Sprintf("%d karakter; idealnya 120-160.", n), 4, 8)
	case n == 0:
		add("meta_length", "Meta description 120-160 karakter", "fail",
			"Meta description (atau excerpt) masih kosong.", 0, 8)
	default:
		add("meta_length", "Meta description 120-160 karakter", "fail",
			fmt.Sprintf("%d karakter; idealnya 120-160.", n), 0, 8)
	}

	// --- Jumlah kata: standar Junandia 800-1000, saran bukan blokir ---
	switch {
	case wordCount >= 800 && wordCount <= 1200:
		add("word_count", "Jumlah kata 800-1000", "pass",
			fmt.Sprintf("%d kata, masuk standar Junandia.", wordCount), 12, 12)
	case wordCount > 1200:
		add("word_count", "Jumlah kata 800-1000", "warn",
			fmt.Sprintf("%d kata; di atas target 800-1000, pastikan tidak bertele-tele.", wordCount), 9, 12)
	case wordCount >= 500:
		add("word_count", "Jumlah kata 800-1000", "warn",
			fmt.Sprintf("%d kata; tambah sekitar %d kata lagi menuju 800.", wordCount, 800-wordCount), 7, 12)
	case wordCount >= 300:
		add("word_count", "Jumlah kata 800-1000", "warn",
			fmt.Sprintf("%d kata; masih jauh dari target 800-1000.", wordCount), 4, 12)
	default:
		add("word_count", "Jumlah kata 800-1000", "fail",
			fmt.Sprintf("%d kata; target standar Junandia 800-1000 kata.", wordCount), 0, 12)
	}

	// --- Heading H2/H3 ada dan urut ---
	headings := headingRe.FindAllStringSubmatch(in.ContentHTML, -1)
	h2, h3, orderOK, seenH2 := 0, 0, true, false
	faq := false
	for _, h := range headings {
		text := normalize(plainText(h[3]))
		if strings.Contains(text, "faq") || strings.Contains(text, "pertanyaan umum") ||
			strings.Contains(text, "tanya jawab") || strings.Contains(text, "sering ditanyakan") {
			faq = true
		}
		switch h[1] {
		case "2":
			h2++
			seenH2 = true
		case "3":
			h3++
			if !seenH2 {
				orderOK = false // H3 sebelum H2 pertama: urutan loncat
			}
		}
	}
	switch {
	case h2 >= 2 && orderOK:
		add("headings", "Heading H2/H3 rapi", "pass",
			fmt.Sprintf("%d H2 dan %d H3, urutan tidak loncat.", h2, h3), 8, 8)
	case h2 == 1 && orderOK:
		add("headings", "Heading H2/H3 rapi", "warn",
			"Baru 1 H2; pecah isi jadi beberapa subjudul H2/H3.", 5, 8)
	case h2 >= 1 && !orderOK:
		add("headings", "Heading H2/H3 rapi", "warn",
			"Ada H3 sebelum H2 pertama; rapikan urutan heading.", 4, 8)
	default:
		add("headings", "Heading H2/H3 rapi", "fail",
			"Belum ada H2; tambahkan subjudul H2/H3 agar isi mudah dipindai.", 0, 8)
	}
	if faq {
		add("faq", "Bagian FAQ", "pass", "Ada heading FAQ/pertanyaan umum.", 4, 4)
	} else {
		add("faq", "Bagian FAQ", "warn",
			"Bila cocok, tambah bagian FAQ (heading \"FAQ\" + tanya-jawab singkat).", 0, 4)
	}

	// --- Gambar: alt text + featured image ---
	// Thumbnail YouTube lite (jb-yt-thumb) dekoratif di dalam tombol
	// ber-aria-label; alt kosongnya disengaja dan tidak dihitung
	// gambar isi tanpa alt (kalau dihitung, artikel berblok YouTube
	// tidak akan pernah lolos gerbang pra-terbit).
	var imgs []string
	for _, img := range imgRe.FindAllString(in.ContentHTML, -1) {
		if !strings.Contains(img, "jb-yt-thumb") {
			imgs = append(imgs, img)
		}
	}
	imgsNoAlt := 0
	for _, img := range imgs {
		m := altRe.FindStringSubmatch(img)
		alt := ""
		if m != nil {
			alt = strings.TrimSpace(m[1] + m[2])
		}
		if alt == "" {
			imgsNoAlt++
		}
	}
	featuredAltOK := !in.FeaturedImage || strings.TrimSpace(in.FeaturedAlt) != ""
	switch {
	case len(imgs) == 0 && featuredAltOK && in.FeaturedImage:
		add("image_alt", "Alt text gambar", "pass",
			"Featured image punya alt text; tidak ada gambar isi tanpa alt.", 6, 6)
	case len(imgs) == 0 && !in.FeaturedImage:
		add("image_alt", "Alt text gambar", "warn",
			"Belum ada gambar; isi alt text saat menambah gambar/featured image.", 3, 6)
	case imgsNoAlt == 0 && featuredAltOK:
		add("image_alt", "Alt text gambar", "pass",
			fmt.Sprintf("Semua %d gambar isi punya alt text.", len(imgs)), 6, 6)
	case imgsNoAlt == 0 && !featuredAltOK:
		add("image_alt", "Alt text gambar", "warn",
			"Gambar isi beres, tapi alt text featured image masih kosong.", 3, 6)
	default:
		add("image_alt", "Alt text gambar", "fail",
			fmt.Sprintf("%d dari %d gambar isi belum punya alt text.", imgsNoAlt, len(imgs)), 0, 6)
	}
	if in.FeaturedImage {
		add("featured_image", "Featured image", "pass", "Featured image terpasang.", 6, 6)
	} else {
		add("featured_image", "Featured image", "fail",
			"Pasang featured image (thumbnail 1280x720) sebelum terbit.", 0, 6)
	}

	// --- Tautan internal & keluar ---
	internal, external := countLinks(in.ContentHTML, in.SiteHost, slug)
	switch {
	case internal >= 2:
		add("internal_links", "Internal link (min. 2)", "pass",
			fmt.Sprintf("%d internal link ke artikel lain.", internal), 8, 8)
	case internal == 1:
		add("internal_links", "Internal link (min. 2)", "warn",
			"Baru 1 internal link; tambah minimal 1 lagi (lihat saran di bawah).", 4, 8)
	default:
		add("internal_links", "Internal link (min. 2)", "fail",
			"Belum ada internal link; sisipkan dari saran artikel relevan di bawah.", 0, 8)
	}
	if external >= 1 {
		add("external_links", "Tautan keluar", "pass",
			fmt.Sprintf("%d tautan ke situs lain (sumber resmi dll).", external), 4, 4)
	} else {
		add("external_links", "Tautan keluar", "warn",
			"Bila ada sumber resmi/rujukan, tautkan 1 tautan keluar.", 0, 4)
	}

	// --- Slug pendek ---
	slugWords := 0
	if slug != "" {
		slugWords = len(strings.Split(slug, "-"))
	}
	switch {
	case slug == "":
		add("slug_length", "Slug pendek", "fail", "Slug masih kosong (isi judul dulu).", 0, 4)
	case runeLen(slug) <= 60 && slugWords <= 8:
		add("slug_length", "Slug pendek", "pass",
			fmt.Sprintf("Slug %d karakter, %d kata.", runeLen(slug), slugWords), 4, 4)
	case runeLen(slug) <= 80:
		add("slug_length", "Slug pendek", "warn",
			fmt.Sprintf("Slug %d karakter; pendekkan ke maks. 60 karakter/8 kata.", runeLen(slug)), 2, 4)
	default:
		add("slug_length", "Slug pendek", "fail",
			fmt.Sprintf("Slug %d karakter, terlalu panjang; target maks. 60.", runeLen(slug)), 0, 4)
	}

	// --- Keterbacaan sederhana Bahasa Indonesia ---
	addReadability(add, in.ContentHTML, contentText, wordCount)

	res := Result{Max: 100, Checks: checks}
	for _, c := range checks {
		res.Score += c.Points
	}
	return res
}

// countLinks menghitung tautan internal (relatif atau host sendiri,
// bukan ke artikel ini sendiri) dan tautan keluar http(s).
func countLinks(contentHTML, siteHost, ownSlug string) (internal, external int) {
	siteHost = strings.ToLower(strings.TrimSpace(siteHost))
	for _, m := range linkRe.FindAllStringSubmatch(contentHTML, -1) {
		href := strings.TrimSpace(html.UnescapeString(m[1] + m[2]))
		lower := strings.ToLower(href)
		switch {
		case href == "" || strings.HasPrefix(href, "#") ||
			strings.HasPrefix(lower, "mailto:") || strings.HasPrefix(lower, "tel:") ||
			strings.HasPrefix(lower, "javascript:"):
			// bukan tautan artikel
		case strings.HasPrefix(href, "/") && !strings.HasPrefix(href, "//"):
			if ownSlug == "" || strings.Trim(href, "/") != ownSlug {
				internal++
			}
		case strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") ||
			strings.HasPrefix(href, "//"):
			host := lower
			host = strings.TrimPrefix(strings.TrimPrefix(host, "https://"), "http://")
			host = strings.TrimPrefix(host, "//")
			if i := strings.IndexAny(host, "/?#"); i >= 0 {
				host = host[:i]
			}
			host = strings.TrimPrefix(host, "www.")
			if siteHost != "" && host == strings.TrimPrefix(siteHost, "www.") {
				// absolut ke situs sendiri: internal, kecuali diri sendiri
				path := href
				if i := strings.Index(path, "://"); i >= 0 {
					path = path[i+3:]
				}
				if i := strings.Index(path, "/"); i >= 0 {
					path = path[i:]
				} else {
					path = "/"
				}
				if ownSlug == "" || strings.Trim(path, "/") != ownSlug {
					internal++
				}
			} else {
				external++
			}
		}
	}
	return internal, external
}

// addReadability menilai rata-rata panjang kalimat (ideal <=20 kata)
// dan paragraf (ideal <=120 kata) — proksi sederhana keterbacaan.
func addReadability(add func(id, label, status, detail string, points, max int),
	contentHTML, contentText string, wordCount int) {
	const id, label = "readability", "Keterbacaan (kalimat & paragraf)"
	if wordCount < 50 {
		add(id, label, "warn", "Konten masih terlalu pendek untuk dinilai keterbacaannya.", 0, 4)
		return
	}
	sentences := 0
	for _, part := range sentenceRe.Split(contentText, -1) {
		if len(words(part)) >= 3 {
			sentences++
		}
	}
	avgSentence := float64(wordCount)
	if sentences > 0 {
		avgSentence = float64(wordCount) / float64(sentences)
	}
	paras := paraRe.FindAllStringSubmatch(contentHTML, -1)
	paraWords, paraCount := 0, 0
	for _, p := range paras {
		if n := len(words(plainText(p[2]))); n > 0 {
			paraWords += n
			paraCount++
		}
	}
	avgPara := 0.0
	if paraCount > 0 {
		avgPara = float64(paraWords) / float64(paraCount)
	}
	sentenceOK := avgSentence <= 20
	paraOK := paraCount == 0 || avgPara <= 120
	detail := fmt.Sprintf("Rata-rata %.0f kata/kalimat", avgSentence)
	if paraCount > 0 {
		detail += fmt.Sprintf(", %.0f kata/paragraf", avgPara)
	}
	detail += " (ideal maks. 20 kata/kalimat, 120 kata/paragraf)."
	switch {
	case sentenceOK && paraOK:
		add(id, label, "pass", detail, 4, 4)
	case sentenceOK || paraOK:
		add(id, label, "warn", detail+" Pecah kalimat/paragraf yang kepanjangan.", 2, 4)
	default:
		add(id, label, "fail", detail+" Pecah jadi kalimat dan paragraf lebih pendek.", 0, 4)
	}
}

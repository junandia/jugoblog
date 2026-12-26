// Package contentaudit memindai kualitas semua artikel terbit
// se-situs (kartu #57): konten tipis, featured image/meta/FAQ/
// internal link yang hilang, alt gambar kosong, judul/meta
// duplikat, artikel yatim (tanpa tautan masuk), dan kemiripan
// judul/isi antarartikel. Logika murni tanpa database supaya bisa
// diuji unit; controller admin memasok artikel terbit dari Store.
//
// Aturan dwibahasa: artikel ID dan EN dinilai terpisah. Internal
// link hanya dihitung bila menunjuk artikel terbit lain dalam
// bahasa yang sama; tautan lintas bahasa tidak menyelamatkan
// artikel dari status yatim dan tidak dihitung sebagai internal
// link keluar. Duplikat/kemiripan juga hanya dibandingkan dalam
// bahasa yang sama (terjemahan memang mirip judulnya secara sah).
package contentaudit

import (
	"fmt"
	"html"
	"regexp"
	"sort"
	"strings"
)

// Jenis masalah. Nilai string stabil: dipakai filter URL, ekspor
// CSV/JSON, dan ringkasan per jenis.
const (
	IssueThinContent       = "thin_content"
	IssueNoFeaturedImage   = "missing_featured_image"
	IssueNoMetaDescription = "missing_meta_description"
	IssueNoFAQ             = "missing_faq"
	IssueNoInternalLinks   = "no_internal_links"
	IssueFewInternalLinks  = "few_internal_links"
	IssueMissingImageAlt   = "missing_image_alt"
	IssueDuplicateTitle    = "duplicate_title"
	IssueDuplicateMeta     = "duplicate_meta"
	IssueOrphan            = "orphan"
	IssueSimilarTitle      = "similar_title"
	IssueSimilarContent    = "similar_content"
)

// IssueLabels label Bahasa Indonesia per jenis masalah (UI admin).
var IssueLabels = map[string]string{
	IssueThinContent:       "Kata terlalu sedikit",
	IssueNoFeaturedImage:   "Tanpa featured image",
	IssueNoMetaDescription: "Tanpa meta description",
	IssueNoFAQ:             "Tanpa FAQ",
	IssueNoInternalLinks:   "Tanpa internal link",
	IssueFewInternalLinks:  "Internal link kurang dari 2",
	IssueMissingImageAlt:   "Alt gambar kosong",
	IssueDuplicateTitle:    "Judul duplikat",
	IssueDuplicateMeta:     "Meta duplikat",
	IssueOrphan:            "Artikel yatim (tanpa link masuk)",
	IssueSimilarTitle:      "Judul mirip artikel lain",
	IssueSimilarContent:    "Isi mirip artikel lain",
}

// IssueOrder urutan tampil ringkasan per jenis.
var IssueOrder = []string{
	IssueThinContent, IssueNoFeaturedImage, IssueNoMetaDescription,
	IssueNoFAQ, IssueNoInternalLinks, IssueFewInternalLinks,
	IssueMissingImageAlt, IssueDuplicateTitle, IssueDuplicateMeta,
	IssueOrphan, IssueSimilarTitle, IssueSimilarContent,
}

// Ambang penilaian. Standar artikel Junandia 800-1000 kata;
// di bawah 300 kata dianggap konten tipis berat.
const (
	TargetWords       = 800
	ThinWords         = 300
	SimilarTitleMin   = 0.70 // Jaccard token judul
	SimilarContentMin = 0.50 // Jaccard shingle 5 kata isi
)

// Article bahan satu artikel terbit yang dinilai.
type Article struct {
	ID              int64  `json:"id"`
	Title           string `json:"title"`
	Slug            string `json:"slug"`
	Language        string `json:"language"` // id | en
	AuthorName      string `json:"author_name"`
	CategoryName    string `json:"category_name"`
	MetaTitle       string `json:"-"`
	MetaDescription string `json:"-"`
	Excerpt         string `json:"-"`
	ContentHTML     string `json:"-"`
	FeaturedImage   bool   `json:"-"`
	FeaturedAlt     string `json:"-"`
	URLPath         string `json:"url_path"`
}

// Issue satu masalah pada satu artikel. Severity "fail" perlu
// diperbaiki, "warn" saran perbaikan.
type Issue struct {
	Type     string `json:"type"`
	Label    string `json:"label"`
	Severity string `json:"severity"`
	Detail   string `json:"detail"`
	Penalty  int    `json:"penalty"`
}

// Result hasil audit satu artikel.
type Result struct {
	Article       Article `json:"article"`
	Score         int     `json:"score"` // 0-100, 100 = tanpa masalah
	WordCount     int     `json:"word_count"`
	OutboundLinks int     `json:"outbound_internal_links"` // ke artikel terbit bahasa sama
	InboundLinks  int     `json:"inbound_internal_links"`  // dari artikel terbit bahasa sama
	Issues        []Issue `json:"issues"`
}

// HasIssue true bila artikel punya masalah jenis tertentu.
func (r Result) HasIssue(issueType string) bool {
	for _, is := range r.Issues {
		if is.Type == issueType {
			return true
		}
	}
	return false
}

// IssueCount jumlah artikel terdampak satu jenis masalah.
type IssueCount struct {
	Type  string `json:"type"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

// LanguageSummary ringkasan satu bahasa.
type LanguageSummary struct {
	Language     string `json:"language"`
	Articles     int    `json:"articles"`
	AverageScore int    `json:"average_score"`
	WithIssues   int    `json:"with_issues"`
	Healthy      int    `json:"healthy"`
}

// Summary ringkasan se-situs.
type Summary struct {
	TotalArticles int               `json:"total_articles"`
	AverageScore  int               `json:"average_score"`
	WithIssues    int               `json:"with_issues"`
	Healthy       int               `json:"healthy"`
	ByLanguage    []LanguageSummary `json:"by_language"`
	ByIssue       []IssueCount      `json:"by_issue"`
}

// Report hasil audit se-situs.
type Report struct {
	Summary Summary  `json:"summary"`
	Results []Result `json:"articles"`
}

var (
	tagRe     = regexp.MustCompile(`(?s)<[^>]*>`)
	headingRe = regexp.MustCompile(`(?is)<h([1-6])(\s[^>]*)?>(.*?)</h[1-6]\s*>`)
	imgRe     = regexp.MustCompile(`(?is)<img\b[^>]*>`)
	altRe     = regexp.MustCompile(`(?is)\balt\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	linkRe    = regexp.MustCompile(`(?is)<a\b[^>]*\bhref\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	nonWordRe = regexp.MustCompile(`[^a-z0-9]+`)
)

// reservedSlugs segmen path pertama yang bukan artikel.
var reservedSlugs = map[string]bool{
	"admin": true, "kategori": true, "category": true, "tag": true,
	"author": true, "cari": true, "feed": true, "static": true,
	"uploads": true, "api": true, "install": true, "membership": true,
	"produk": true, "donasi": true, "newsletter": true, "en": true,
	"sitemap.xml": true, "robots.txt": true, "ads.txt": true,
}

func plainText(s string) string {
	s = tagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.Join(strings.Fields(s), " ")
}

func normalize(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(html.UnescapeString(s)), " "))
}

// tokens kata alfanumerik ternormalisasi dari teks.
func tokens(s string) []string {
	s = nonWordRe.ReplaceAllString(normalize(s), " ")
	return strings.Fields(s)
}

func tokenSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, t := range tokens(s) {
		out[t] = true
	}
	return out
}

func jaccard(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	small, big := a, b
	if len(b) < len(a) {
		small, big = b, a
	}
	inter := 0
	for k := range small {
		if big[k] {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

// shingles himpunan rangkaian 5 kata berurutan; isi sangat pendek
// memakai token tunggal agar tetap bisa dibandingkan.
func shingles(words []string) map[string]bool {
	out := map[string]bool{}
	if len(words) < 5 {
		for _, w := range words {
			out[w] = true
		}
		return out
	}
	for i := 0; i+5 <= len(words); i++ {
		out[strings.Join(words[i:i+5], " ")] = true
	}
	return out
}

func hasFAQ(contentHTML string) bool {
	for _, h := range headingRe.FindAllStringSubmatch(contentHTML, -1) {
		text := normalize(plainText(h[3]))
		if strings.Contains(text, "faq") || strings.Contains(text, "pertanyaan umum") ||
			strings.Contains(text, "tanya jawab") || strings.Contains(text, "sering ditanyakan") ||
			strings.Contains(text, "frequently asked") {
			return true
		}
	}
	return false
}

// linkTarget mengurai href menjadi (bahasa, slug) artikel tujuan.
// ok=false bila bukan tautan artikel internal (eksternal, arsip,
// halaman fitur, anchor, mailto, dst.). siteHost host situs sendiri
// untuk tautan absolut; kosong berarti hanya tautan relatif.
func linkTarget(href, siteHost string) (lang, slug string, ok bool) {
	href = strings.TrimSpace(html.UnescapeString(href))
	lower := strings.ToLower(href)
	if href == "" || strings.HasPrefix(href, "#") ||
		strings.HasPrefix(lower, "mailto:") || strings.HasPrefix(lower, "tel:") ||
		strings.HasPrefix(lower, "javascript:") {
		return "", "", false
	}
	path := href
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") ||
		strings.HasPrefix(href, "//") {
		rest := strings.TrimPrefix(strings.TrimPrefix(lower, "https://"), "http://")
		rest = strings.TrimPrefix(rest, "//")
		host := rest
		if i := strings.IndexAny(host, "/?#"); i >= 0 {
			host = host[:i]
		}
		host = strings.TrimPrefix(host, "www.")
		if siteHost == "" || host != strings.TrimPrefix(strings.ToLower(siteHost), "www.") {
			return "", "", false
		}
		// Path dari href asli (huruf slug dipertahankan).
		orig := href
		if i := strings.Index(orig, "://"); i >= 0 {
			orig = orig[i+3:]
		}
		orig = strings.TrimPrefix(orig, "//")
		if i := strings.Index(orig, "/"); i >= 0 {
			path = orig[i:]
		} else {
			return "", "", false
		}
	}
	if !strings.HasPrefix(path, "/") {
		return "", "", false
	}
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	parts := strings.FieldsFunc(path, func(r rune) bool { return r == '/' })
	lang = "id"
	if len(parts) > 0 && parts[0] == "en" {
		lang = "en"
		parts = parts[1:]
	}
	if len(parts) != 1 || reservedSlugs[parts[0]] {
		return "", "", false
	}
	return lang, parts[0], true
}

// Analyze menilai semua artikel terbit. siteHost boleh kosong.
func Analyze(articles []Article, siteHost string) Report {
	n := len(articles)
	results := make([]Result, n)
	// Indeks slug per bahasa untuk resolusi internal link.
	bySlug := map[string]int{} // "id/slug" -> indeks
	for i, a := range articles {
		lang := a.Language
		if lang != "en" {
			lang = "id"
			articles[i].Language = lang
		}
		bySlug[lang+"/"+a.Slug] = i
		results[i] = Result{Article: articles[i], Score: 100, Issues: []Issue{}}
	}

	add := func(i int, issueType, severity, detail string, penalty int) {
		results[i].Issues = append(results[i].Issues, Issue{
			Type: issueType, Label: IssueLabels[issueType],
			Severity: severity, Detail: detail, Penalty: penalty,
		})
	}

	// --- Graf internal link per bahasa ---
	outbound := make([]map[int]bool, n)
	inbound := make([]map[int]bool, n)
	for i := range articles {
		outbound[i] = map[int]bool{}
		inbound[i] = map[int]bool{}
	}
	for i, a := range articles {
		for _, m := range linkRe.FindAllStringSubmatch(a.ContentHTML, -1) {
			lang, slug, ok := linkTarget(m[1]+m[2], siteHost)
			if !ok || lang != a.Language {
				continue // lintas bahasa tidak dihitung
			}
			j, found := bySlug[lang+"/"+slug]
			if !found || j == i {
				continue
			}
			outbound[i][j] = true
			inbound[j][i] = true
		}
	}

	// --- Duplikat judul / meta (per bahasa) ---
	dupGroups := func(key func(Article) string) map[int][]int {
		groups := map[string][]int{}
		for i, a := range articles {
			k := key(a)
			if k == "" {
				continue
			}
			groups[a.Language+"/"+k] = append(groups[a.Language+"/"+k], i)
		}
		out := map[int][]int{}
		for _, idxs := range groups {
			if len(idxs) < 2 {
				continue
			}
			for _, i := range idxs {
				out[i] = idxs
			}
		}
		return out
	}
	dupTitle := dupGroups(func(a Article) string { return normalize(a.Title) })
	dupMetaTitle := dupGroups(func(a Article) string { return normalize(a.MetaTitle) })
	dupMetaDesc := dupGroups(func(a Article) string { return normalize(a.MetaDescription) })

	// --- Kemiripan judul & isi (per bahasa, kandidat via indeks) ---
	titleSets := make([]map[string]bool, n)
	contentShingles := make([]map[string]bool, n)
	for i, a := range articles {
		titleSets[i] = tokenSet(a.Title)
		contentShingles[i] = shingles(tokens(plainText(a.ContentHTML)))
	}
	// candidatePairs pasangan indeks sebahasa yang berbagi minimal
	// satu kunci indeks (token judul / shingle isi), supaya situs
	// besar tidak membayar O(n^2) penuh.
	candidatePairs := func(sets []map[string]bool) map[[2]int]bool {
		index := map[string][]int{}
		for i, set := range sets {
			for k := range set {
				key := articles[i].Language + "/" + k
				index[key] = append(index[key], i)
			}
		}
		pairs := map[[2]int]bool{}
		for _, idxs := range index {
			if len(idxs) > 200 {
				continue // kunci terlalu umum (boilerplate), lewati
			}
			for x := 0; x < len(idxs); x++ {
				for y := x + 1; y < len(idxs); y++ {
					pairs[[2]int{idxs[x], idxs[y]}] = true
				}
			}
		}
		return pairs
	}
	type similar struct {
		other int
		score float64
	}
	bestSimilarTitle := map[int]similar{}
	for pair := range candidatePairs(titleSets) {
		i, j := pair[0], pair[1]
		if normalize(articles[i].Title) == normalize(articles[j].Title) {
			continue // sudah dilaporkan sebagai duplikat persis
		}
		if s := jaccard(titleSets[i], titleSets[j]); s >= SimilarTitleMin {
			if cur, ok := bestSimilarTitle[i]; !ok || s > cur.score {
				bestSimilarTitle[i] = similar{j, s}
			}
			if cur, ok := bestSimilarTitle[j]; !ok || s > cur.score {
				bestSimilarTitle[j] = similar{i, s}
			}
		}
	}
	bestSimilarContent := map[int]similar{}
	for pair := range candidatePairs(contentShingles) {
		i, j := pair[0], pair[1]
		if s := jaccard(contentShingles[i], contentShingles[j]); s >= SimilarContentMin {
			if cur, ok := bestSimilarContent[i]; !ok || s > cur.score {
				bestSimilarContent[i] = similar{j, s}
			}
			if cur, ok := bestSimilarContent[j]; !ok || s > cur.score {
				bestSimilarContent[j] = similar{i, s}
			}
		}
	}

	// --- Penilaian per artikel ---
	for i, a := range articles {
		text := plainText(a.ContentHTML)
		words := len(strings.Fields(text))
		results[i].WordCount = words
		results[i].OutboundLinks = len(outbound[i])
		results[i].InboundLinks = len(inbound[i])

		switch {
		case words < ThinWords:
			add(i, IssueThinContent, "fail",
				fmt.Sprintf("%d kata; di bawah %d kata tergolong konten tipis (target %d-%d).", words, ThinWords, TargetWords, TargetWords+200), 20)
		case words < 500:
			add(i, IssueThinContent, "warn",
				fmt.Sprintf("%d kata; tambah sekitar %d kata lagi menuju %d.", words, TargetWords-words, TargetWords), 12)
		case words < TargetWords:
			add(i, IssueThinContent, "warn",
				fmt.Sprintf("%d kata; sedikit lagi menuju target %d kata.", words, TargetWords), 6)
		}
		if !a.FeaturedImage {
			add(i, IssueNoFeaturedImage, "fail", "Belum ada featured image (thumbnail).", 10)
		}
		if strings.TrimSpace(a.MetaDescription) == "" {
			if strings.TrimSpace(a.Excerpt) != "" {
				add(i, IssueNoMetaDescription, "warn",
					"Meta description kosong; excerpt dipakai sebagai cadangan.", 4)
			} else {
				add(i, IssueNoMetaDescription, "fail",
					"Meta description dan excerpt sama-sama kosong.", 10)
			}
		}
		if !hasFAQ(a.ContentHTML) {
			add(i, IssueNoFAQ, "warn", "Belum ada bagian FAQ (heading FAQ/pertanyaan umum).", 5)
		}
		switch len(outbound[i]) {
		case 0:
			add(i, IssueNoInternalLinks, "fail",
				"Tidak menaut ke artikel terbit lain dalam bahasa yang sama.", 12)
		case 1:
			add(i, IssueFewInternalLinks, "warn",
				"Baru 1 internal link; target minimal 2.", 6)
		}
		if len(inbound[i]) == 0 && n > 1 {
			add(i, IssueOrphan, "fail",
				"Tidak ada artikel terbit lain (bahasa sama) yang menaut ke artikel ini.", 10)
		}
		imgs := imgRe.FindAllString(a.ContentHTML, -1)
		noAlt := 0
		for _, img := range imgs {
			m := altRe.FindStringSubmatch(img)
			alt := ""
			if m != nil {
				alt = strings.TrimSpace(m[1] + m[2])
			}
			if alt == "" {
				noAlt++
			}
		}
		featuredAltMissing := a.FeaturedImage && strings.TrimSpace(a.FeaturedAlt) == ""
		switch {
		case noAlt > 0 && featuredAltMissing:
			add(i, IssueMissingImageAlt, "fail",
				fmt.Sprintf("%d dari %d gambar isi tanpa alt text; alt featured image juga kosong.", noAlt, len(imgs)), 8)
		case noAlt > 0:
			add(i, IssueMissingImageAlt, "fail",
				fmt.Sprintf("%d dari %d gambar isi belum punya alt text.", noAlt, len(imgs)), 8)
		case featuredAltMissing:
			add(i, IssueMissingImageAlt, "warn", "Alt text featured image masih kosong.", 4)
		}
		if idxs, ok := dupTitle[i]; ok {
			add(i, IssueDuplicateTitle, "fail",
				fmt.Sprintf("Judul sama persis dengan %d artikel lain (bahasa sama).", len(idxs)-1), 12)
		}
		if idxs, ok := dupMetaTitle[i]; ok {
			add(i, IssueDuplicateMeta, "warn",
				fmt.Sprintf("Meta title sama persis dengan %d artikel lain.", len(idxs)-1), 6)
		}
		if idxs, ok := dupMetaDesc[i]; ok {
			add(i, IssueDuplicateMeta, "warn",
				fmt.Sprintf("Meta description sama persis dengan %d artikel lain.", len(idxs)-1), 6)
		}
		if sim, ok := bestSimilarTitle[i]; ok {
			add(i, IssueSimilarTitle, "warn",
				fmt.Sprintf("Judul %.0f%% mirip dengan \"%s\" (/%s/).", sim.score*100,
					articles[sim.other].Title, articles[sim.other].Slug), 8)
		}
		if sim, ok := bestSimilarContent[i]; ok {
			penalty := 15
			if sim.score >= 0.8 {
				penalty = 20
			}
			add(i, IssueSimilarContent, "fail",
				fmt.Sprintf("Isi %.0f%% mirip dengan \"%s\" (/%s/); gabungkan atau bedakan sudut bahasannya.",
					sim.score*100, articles[sim.other].Title, articles[sim.other].Slug), penalty)
		}

		score := 100
		for _, is := range results[i].Issues {
			score -= is.Penalty
		}
		if score < 0 {
			score = 0
		}
		results[i].Score = score
		// Urutkan masalah: fail dulu, lalu penalti terbesar.
		sort.SliceStable(results[i].Issues, func(x, y int) bool {
			a, b := results[i].Issues[x], results[i].Issues[y]
			if a.Severity != b.Severity {
				return a.Severity == "fail"
			}
			return a.Penalty > b.Penalty
		})
	}

	// Urutan bawaan laporan: skor terburuk dulu.
	sort.SliceStable(results, func(x, y int) bool {
		if results[x].Score != results[y].Score {
			return results[x].Score < results[y].Score
		}
		return results[x].Article.Title < results[y].Article.Title
	})

	return Report{Summary: summarize(results), Results: results}
}

func summarize(results []Result) Summary {
	sum := Summary{TotalArticles: len(results)}
	langAgg := map[string]*LanguageSummary{}
	issueCounts := map[string]int{}
	totalScore := 0
	for _, r := range results {
		totalScore += r.Score
		lang := r.Article.Language
		agg, ok := langAgg[lang]
		if !ok {
			agg = &LanguageSummary{Language: lang}
			langAgg[lang] = agg
		}
		agg.Articles++
		agg.AverageScore += r.Score // sementara jumlah, dirata-rata di bawah
		if len(r.Issues) == 0 {
			sum.Healthy++
			agg.Healthy++
		} else {
			sum.WithIssues++
			agg.WithIssues++
		}
		seen := map[string]bool{}
		for _, is := range r.Issues {
			if !seen[is.Type] {
				seen[is.Type] = true
				issueCounts[is.Type]++
			}
		}
	}
	if len(results) > 0 {
		sum.AverageScore = totalScore / len(results)
	}
	for _, lang := range []string{"id", "en"} {
		if agg, ok := langAgg[lang]; ok {
			if agg.Articles > 0 {
				agg.AverageScore /= agg.Articles
			}
			sum.ByLanguage = append(sum.ByLanguage, *agg)
		}
	}
	for _, t := range IssueOrder {
		sum.ByIssue = append(sum.ByIssue, IssueCount{
			Type: t, Label: IssueLabels[t], Count: issueCounts[t],
		})
	}
	return sum
}

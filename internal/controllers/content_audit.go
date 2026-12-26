package controllers

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/junandia/jugoblog/internal/contentaudit"
	"github.com/junandia/jugoblog/internal/models"
)

// Audit Kualitas Konten & Internal Link se-situs (kartu #57):
// halaman admin memindai semua artikel terbit (ID+EN terpisah)
// dan melaporkan konten tipis, featured image/meta/FAQ/internal
// link hilang, alt kosong, judul/meta/focus keyword duplikat,
// artikel yatim, artikel basi >6 bulan, dan kemiripan judul/isi
// — skor 0-100 per artikel + ringkasan se-situs, filter bahasa/
// jenis masalah/kategori/author/pencarian, sortir, ekspor
// CSV/JSON mengikuti filter, dan saran tautan relevan 1-klik
// sisip (paragraf "Baca juga", revisi tersimpan sebelum ubah).
//
// RBAC: admin + editor saja (route contentManager, sama seperti
// Komentar/Analytics yang juga data se-situs); author ditolak 403
// karena laporan memuat artikel semua penulis. Author tetap
// melihat skor artikelnya sendiri lewat SEO checker di editor.

type contentAuditData struct {
	Page
	Report      contentaudit.Report
	Results     []contentaudit.Result // sesudah filter/sortir
	Lang        string                // all | id | en
	Issue       string                // jenis masalah terpilih, "" = semua
	Category    string                // slug kategori terpilih, "" = semua
	Author      string                // slug author terpilih, "" = semua
	Categories  []auditFilterOption
	Authors     []auditFilterOption
	Query       string
	Sort        string
	IssueLabels map[string]string
	ExportQuery string // query string filter untuk tautan ekspor
	BackQuery   string // filter aktif untuk kembali sesudah sisip tautan
}

// auditFilterOption satu pilihan dropdown filter kategori/author
// (hanya yang benar-benar punya artikel terbit di laporan).
type auditFilterOption struct {
	Slug  string
	Name  string
	Count int
}

// contentAuditFilter filter aktif halaman audit.
type contentAuditFilter struct {
	Lang, Issue, Category, Author, Query, Sort string
}

func (a *App) contentAuditReport(r *http.Request) (contentaudit.Report, error) {
	posts, err := a.Store.PublishedPostsForAudit(r.Context())
	if err != nil {
		return contentaudit.Report{}, err
	}
	articles := make([]contentaudit.Article, 0, len(posts))
	for _, p := range posts {
		content := p.ContentHTML
		if strings.TrimSpace(content) == "" && len(p.Content) > 0 {
			// Mode dummy tanpa database: paragraf contoh.
			var b strings.Builder
			for _, para := range p.Content {
				b.WriteString("<p>" + para + "</p>")
			}
			content = b.String()
		}
		tagSlugs := make([]string, 0, len(p.Tags))
		for _, t := range p.Tags {
			tagSlugs = append(tagSlugs, t.Slug)
		}
		articles = append(articles, contentaudit.Article{
			ID: p.ID, Title: p.Title, Slug: p.Slug, Language: p.Lang(),
			AuthorID: p.AuthorID, AuthorName: p.AuthorName, AuthorSlug: p.AuthorSlug,
			CategoryID: p.CategoryID, CategoryName: p.CategoryName,
			CategorySlug: p.CategorySlug, Tags: tagSlugs,
			FocusKeyword: p.FocusKeyword, UpdatedAt: p.UpdatedAt,
			MetaTitle: p.MetaTitle, MetaDescription: p.MetaDescription,
			Excerpt: p.Excerpt, ContentHTML: content,
			FeaturedImage: p.FeaturedImageURL != "" || p.FeaturedImageID > 0,
			FeaturedAlt:   p.FeaturedImageAlt,
			URLPath:       p.URLPath(),
		})
	}
	return contentaudit.AnalyzeAt(articles, a.siteHost(), time.Now().In(models.Jakarta)), nil
}

// filterContentAudit menerapkan filter bahasa/jenis masalah/
// kategori/author/pencarian + sortir dari query string. Nilai tak
// dikenal jatuh ke bawaan (semua bahasa, skor terburuk dulu);
// slug kategori/author yang tidak ada di laporan menghasilkan
// daftar kosong yang jujur (bukan diam-diam semua artikel).
func filterContentAudit(rep contentaudit.Report, r *http.Request) ([]contentaudit.Result, contentAuditFilter) {
	q := r.URL.Query()
	f := contentAuditFilter{
		Lang:     q.Get("lang"),
		Issue:    q.Get("issue"),
		Category: strings.TrimSpace(q.Get("category")),
		Author:   strings.TrimSpace(q.Get("author")),
		Query:    strings.TrimSpace(q.Get("q")),
		Sort:     q.Get("sort"),
	}
	if f.Lang != "id" && f.Lang != "en" {
		f.Lang = "all"
	}
	if _, ok := contentaudit.IssueLabels[f.Issue]; !ok {
		f.Issue = ""
	}
	switch f.Sort {
	case "score_desc", "title", "words_asc", "issues_desc", "updated_asc":
	default:
		f.Sort = "score_asc"
	}
	lowerQ := strings.ToLower(f.Query)
	var results []contentaudit.Result
	for _, res := range rep.Results {
		if f.Lang != "all" && res.Article.Language != f.Lang {
			continue
		}
		if f.Issue != "" && !res.HasIssue(f.Issue) {
			continue
		}
		if f.Category != "" && res.Article.CategorySlug != f.Category {
			continue
		}
		if f.Author != "" && res.Article.AuthorSlug != f.Author {
			continue
		}
		if lowerQ != "" &&
			!strings.Contains(strings.ToLower(res.Article.Title), lowerQ) &&
			!strings.Contains(strings.ToLower(res.Article.Slug), lowerQ) {
			continue
		}
		results = append(results, res)
	}
	sort.SliceStable(results, func(i, j int) bool {
		a, b := results[i], results[j]
		switch f.Sort {
		case "score_desc":
			return a.Score > b.Score
		case "title":
			return strings.ToLower(a.Article.Title) < strings.ToLower(b.Article.Title)
		case "words_asc":
			return a.WordCount < b.WordCount
		case "issues_desc":
			if len(a.Issues) != len(b.Issues) {
				return len(a.Issues) > len(b.Issues)
			}
			return a.Score < b.Score
		case "updated_asc": // paling lama tidak diperbarui dulu
			ua, ub := a.Article.UpdatedAt, b.Article.UpdatedAt
			if ua.IsZero() != ub.IsZero() {
				return ub.IsZero() // yang diketahui tanggalnya dulu
			}
			if !ua.Equal(ub) {
				return ua.Before(ub)
			}
			return a.Score < b.Score
		default: // score_asc: terburuk dulu
			if a.Score != b.Score {
				return a.Score < b.Score
			}
			return a.Article.Title < b.Article.Title
		}
	})
	return results, f
}

// auditFilterOptions pilihan kategori/author dari laporan (urut
// nama, dengan jumlah artikel terbit masing-masing).
func auditFilterOptions(rep contentaudit.Report) (categories, authors []auditFilterOption) {
	catIdx := map[string]int{}
	authIdx := map[string]int{}
	for _, res := range rep.Results {
		if slug := res.Article.CategorySlug; slug != "" {
			if i, ok := catIdx[slug]; ok {
				categories[i].Count++
			} else {
				catIdx[slug] = len(categories)
				name := res.Article.CategoryName
				if name == "" {
					name = slug
				}
				categories = append(categories, auditFilterOption{Slug: slug, Name: name, Count: 1})
			}
		}
		if slug := res.Article.AuthorSlug; slug != "" {
			if i, ok := authIdx[slug]; ok {
				authors[i].Count++
			} else {
				authIdx[slug] = len(authors)
				name := res.Article.AuthorName
				if name == "" {
					name = slug
				}
				authors = append(authors, auditFilterOption{Slug: slug, Name: name, Count: 1})
			}
		}
	}
	sort.Slice(categories, func(i, j int) bool { return categories[i].Name < categories[j].Name })
	sort.Slice(authors, func(i, j int) bool { return authors[i].Name < authors[j].Name })
	return categories, authors
}

// AdminContentAudit menangani GET /admin/content-audit.
func (a *App) AdminContentAudit(w http.ResponseWriter, r *http.Request) {
	rep, err := a.contentAuditReport(r)
	if err != nil {
		a.serverError(w, "audit konten", err)
		return
	}
	results, f := filterContentAudit(rep, r)
	categories, authors := auditFilterOptions(rep)
	exportQuery := r.URL.Query().Encode()
	p := a.page(w, r, "Audit Konten — JuGoBlog")
	p.Active = "content-audit"
	a.render(w, "admin_content_audit", contentAuditData{
		Page: p, Report: rep, Results: results,
		Lang: f.Lang, Issue: f.Issue, Category: f.Category, Author: f.Author,
		Categories: categories, Authors: authors,
		Query: f.Query, Sort: f.Sort,
		IssueLabels: contentaudit.IssueLabels, ExportQuery: exportQuery,
		BackQuery: exportQuery,
	}, http.StatusOK)
}

// AdminContentAuditExport menangani GET /admin/content-audit/export
// ?format=csv|json dengan filter yang sama seperti halaman audit.
func (a *App) AdminContentAuditExport(w http.ResponseWriter, r *http.Request) {
	rep, err := a.contentAuditReport(r)
	if err != nil {
		a.serverError(w, "ekspor audit konten", err)
		return
	}
	results, _ := filterContentAudit(rep, r)
	stamp := time.Now().In(models.Jakarta).Format("2006-01-02")
	if r.URL.Query().Get("format") == "json" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition",
			fmt.Sprintf(`attachment; filename="audit-konten-%s.json"`, stamp))
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(struct {
			GeneratedAt string                `json:"generated_at"`
			Summary     contentaudit.Summary  `json:"summary"`
			Articles    []contentaudit.Result `json:"articles"`
		}{
			GeneratedAt: time.Now().In(models.Jakarta).Format(time.RFC3339),
			Summary:     rep.Summary,
			Articles:    results,
		})
		return
	}
	// Bawaan CSV: satu baris per artikel, masalah digabung "; ".
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition",
		fmt.Sprintf(`attachment; filename="audit-konten-%s.csv"`, stamp))
	w.Header().Set("Cache-Control", "no-store")
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{
		"id", "judul", "slug", "bahasa", "url", "penulis", "kategori",
		"focus_keyword", "terakhir_diperbarui",
		"skor", "jumlah_kata", "link_masuk", "link_keluar", "masalah",
	})
	for _, res := range results {
		var problems []string
		for _, is := range res.Issues {
			problems = append(problems, is.Type+": "+is.Detail)
		}
		_ = cw.Write([]string{
			strconv.FormatInt(res.Article.ID, 10), res.Article.Title,
			res.Article.Slug, res.Article.Language, res.Article.URLPath,
			res.Article.AuthorName, res.Article.CategoryName,
			res.Article.FocusKeyword, updatedCSV(res.Article.UpdatedAt),
			strconv.Itoa(res.Score), strconv.Itoa(res.WordCount),
			strconv.Itoa(res.InboundLinks), strconv.Itoa(res.OutboundLinks),
			strings.Join(problems, "; "),
		})
	}
	cw.Flush()
}

// updatedCSV updated_at apa adanya untuk ekspor (kosong bila tidak
// diketahui, tidak dikarang).
func updatedCSV(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.In(models.Jakarta).Format("2006-01-02 15:04")
}

// AdminContentAuditInsertLink menangani POST
// /admin/content-audit/insert-link: sisip 1 klik tautan internal
// relevan dari saran audit. RBAC admin/editor + CSRF ditegakkan
// route contentManager. Keamanan isi:
//   - sumber & tujuan wajib artikel (type post) terbit tampil,
//     bahasa sama, bukan artikel yang sama;
//   - hanya paragraf "Baca juga" yang ditambah/ditambahi, konten
//     lain tidak diubah; judul tujuan di-escape lalu seluruh isi
//     tetap melewati sanitizer SavePost;
//   - revisi keadaan sebelum ubah tersimpan (RevisionAuthorID)
//     dalam transaksi yang sama;
//   - tautan yang sudah ada tidak diduplikat dan tidak menulis
//     apa pun (klik ulang aman).
func (a *App) AdminContentAuditInsertLink(w http.ResponseWriter, r *http.Request) {
	back := func(flash, errMsg string) {
		// Kembali ke daftar audit dengan filter yang sama; query
		// dari form hanya dipakai sebagai parameter halaman ini
		// (bukan URL bebas, jadi tidak ada open redirect).
		vals, _ := url.ParseQuery(r.FormValue("back"))
		vals.Del("flash")
		vals.Del("error")
		if flash != "" {
			vals.Set("flash", flash)
		}
		if errMsg != "" {
			vals.Set("error", errMsg)
		}
		http.Redirect(w, r, "/admin/content-audit?"+vals.Encode(), http.StatusSeeOther)
	}
	sourceID, err1 := strconv.ParseInt(r.FormValue("source_id"), 10, 64)
	targetID, err2 := strconv.ParseInt(r.FormValue("target_id"), 10, 64)
	if err1 != nil || err2 != nil || sourceID <= 0 || targetID <= 0 || sourceID == targetID {
		back("", "Sisip tautan gagal: artikel sumber/tujuan tidak valid.")
		return
	}
	source, err := a.Store.GetPostAdmin(r.Context(), sourceID)
	if errors.Is(err, models.ErrPostNotFound) {
		back("", "Sisip tautan gagal: artikel sumber tidak ditemukan.")
		return
	}
	if err != nil {
		a.serverError(w, "sisip tautan audit", err)
		return
	}
	target, err := a.Store.GetPostAdmin(r.Context(), targetID)
	if errors.Is(err, models.ErrPostNotFound) {
		back("", "Sisip tautan gagal: artikel tujuan tidak ditemukan.")
		return
	}
	if err != nil {
		a.serverError(w, "sisip tautan audit", err)
		return
	}
	now := time.Now().In(models.Jakarta)
	if source.Type != "post" || target.Type != "post" ||
		!source.VisibleAt(now) || !target.VisibleAt(now) {
		back("", "Sisip tautan gagal: sumber dan tujuan harus artikel terbit.")
		return
	}
	if source.Lang() != target.Lang() {
		back("", "Sisip tautan gagal: tautan saran audit hanya dalam bahasa yang sama.")
		return
	}
	newContent, inserted := contentaudit.InsertInternalLink(
		source.ContentHTML, target.URLPath(), target.Title, source.Lang(), a.siteHost())
	if !inserted {
		back(fmt.Sprintf("Tautan dari %q ke %q sudah ada, tidak diduplikat.",
			source.Title, target.Title), "")
		return
	}
	user, _ := a.currentUser(r)
	source.ContentHTML = newContent
	source.RevisionAuthorID = user.ID
	if _, err := a.Store.SavePost(r.Context(), source); err != nil {
		a.serverError(w, "sisip tautan audit", err)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "post.internal_link_insert", "post", source.ID, source.Title,
		"tautan sisip audit ke "+target.URLPath()+" ("+target.Title+")")
	back(fmt.Sprintf("Tautan internal disisipkan: %q sekarang menaut ke %q (paragraf Baca juga di akhir artikel; revisi sebelum perubahan tersimpan).",
		source.Title, target.Title), "")
}

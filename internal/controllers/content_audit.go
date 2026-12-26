package controllers

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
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
// link hilang, alt kosong, judul/meta duplikat, artikel yatim,
// dan kemiripan judul/isi — skor 0-100 per artikel + ringkasan
// se-situs, filter/sortir, ekspor CSV/JSON.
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
	Query       string
	Sort        string
	IssueLabels map[string]string
	ExportQuery string // query string filter untuk tautan ekspor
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
		articles = append(articles, contentaudit.Article{
			ID: p.ID, Title: p.Title, Slug: p.Slug, Language: p.Lang(),
			AuthorName: p.AuthorName, CategoryName: p.CategoryName,
			MetaTitle: p.MetaTitle, MetaDescription: p.MetaDescription,
			Excerpt: p.Excerpt, ContentHTML: content,
			FeaturedImage: p.FeaturedImageURL != "" || p.FeaturedImageID > 0,
			FeaturedAlt:   p.FeaturedImageAlt,
			URLPath:       p.URLPath(),
		})
	}
	return contentaudit.Analyze(articles, a.siteHost()), nil
}

// filterContentAudit menerapkan filter bahasa/jenis masalah/
// pencarian + sortir dari query string. Nilai tak dikenal jatuh
// ke bawaan (semua bahasa, skor terburuk dulu).
func filterContentAudit(rep contentaudit.Report, r *http.Request) (results []contentaudit.Result, lang, issue, query, sortBy string) {
	q := r.URL.Query()
	lang = q.Get("lang")
	if lang != "id" && lang != "en" {
		lang = "all"
	}
	issue = q.Get("issue")
	if _, ok := contentaudit.IssueLabels[issue]; !ok {
		issue = ""
	}
	query = strings.TrimSpace(q.Get("q"))
	sortBy = q.Get("sort")
	switch sortBy {
	case "score_desc", "title", "words_asc", "issues_desc":
	default:
		sortBy = "score_asc"
	}
	lowerQ := strings.ToLower(query)
	for _, res := range rep.Results {
		if lang != "all" && res.Article.Language != lang {
			continue
		}
		if issue != "" && !res.HasIssue(issue) {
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
		switch sortBy {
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
		default: // score_asc: terburuk dulu
			if a.Score != b.Score {
				return a.Score < b.Score
			}
			return a.Article.Title < b.Article.Title
		}
	})
	return results, lang, issue, query, sortBy
}

// AdminContentAudit menangani GET /admin/content-audit.
func (a *App) AdminContentAudit(w http.ResponseWriter, r *http.Request) {
	rep, err := a.contentAuditReport(r)
	if err != nil {
		a.serverError(w, "audit konten", err)
		return
	}
	results, lang, issue, query, sortBy := filterContentAudit(rep, r)
	exportQuery := r.URL.Query().Encode()
	p := a.page(w, r, "Audit Konten — JuGoBlog")
	p.Active = "content-audit"
	a.render(w, "admin_content_audit", contentAuditData{
		Page: p, Report: rep, Results: results,
		Lang: lang, Issue: issue, Query: query, Sort: sortBy,
		IssueLabels: contentaudit.IssueLabels, ExportQuery: exportQuery,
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
	results, _, _, _, _ := filterContentAudit(rep, r)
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
			strconv.Itoa(res.Score), strconv.Itoa(res.WordCount),
			strconv.Itoa(res.InboundLinks), strconv.Itoa(res.OutboundLinks),
			strings.Join(problems, "; "),
		})
	}
	cw.Flush()
}

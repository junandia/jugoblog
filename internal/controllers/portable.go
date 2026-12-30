package controllers

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/junandia/jugoblog/internal/models"
)

// Format ekspor portabel JuGoBlog (JSON). Tidak memuat password/token/secret.
type portableExport struct {
	Format     string           `json:"format"`
	Version    int              `json:"version"`
	ExportedAt string           `json:"exported_at"`
	SiteTitle  string           `json:"site_title"`
	Categories []map[string]any `json:"categories"`
	Tags       []map[string]any `json:"tags"`
	Series     []map[string]any `json:"series,omitempty"` // seri artikel (kartu #63)
	Posts      []map[string]any `json:"posts"`
}

func (a *App) buildExport(r *http.Request) (portableExport, error) {
	exp := portableExport{Format: "jugoblog-export", Version: 1,
		ExportedAt: time.Now().In(models.Jakarta).Format(time.RFC3339), SiteTitle: a.Cfg.SiteTitle}
	cats, err := a.Store.Categories(r.Context())
	if err != nil {
		return exp, err
	}
	for _, c := range cats {
		exp.Categories = append(exp.Categories, map[string]any{"slug": c.Slug, "name": c.Name, "description": c.Description})
	}
	tags, err := a.Store.Tags(r.Context())
	if err != nil {
		return exp, err
	}
	for _, t := range tags {
		exp.Tags = append(exp.Tags, map[string]any{"slug": t.Slug, "name": t.Name})
	}
	if seriesList, err := a.Store.ListSeries(r.Context(), ""); err == nil {
		for _, sr := range seriesList {
			exp.Series = append(exp.Series, map[string]any{
				"slug": sr.Slug, "language": sr.Lang(), "title": sr.Title,
				"description": sr.Description,
			})
		}
	}
	posts, err := a.Store.ListAllPostsAdmin(r.Context())
	if err != nil {
		return exp, err
	}
	for _, p := range posts {
		full, err := a.Store.GetPostAdmin(r.Context(), p.ID)
		if err != nil {
			continue
		}
		tagSlugs := []string{}
		for _, t := range full.Tags {
			tagSlugs = append(tagSlugs, t.Slug)
		}
		exp.Posts = append(exp.Posts, map[string]any{
			"title": full.Title, "slug": full.Slug, "excerpt": full.Excerpt,
			"content": full.ContentHTML, "status": full.Status, "type": full.Type,
			"language": full.Lang(), "category": full.CategorySlug, "tags": tagSlugs,
			"featured_image_url": full.FeaturedImageURL, "featured_alt": full.FeaturedImageAlt,
			"meta_title": full.MetaTitle, "meta_description": full.MetaDescription,
			"focus_keyword": full.FocusKeyword, "canonical_url": full.CanonicalURL,
			"series_slug": full.SeriesSlug, "series_order": full.SeriesOrder,
			"published_at": full.PublishedAt.Format(time.RFC3339),
		})
	}
	return exp, nil
}

func (a *App) AdminExport(w http.ResponseWriter, r *http.Request) {
	exp, err := a.buildExport(r)
	if err != nil {
		a.serverError(w, "ekspor", err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="jugoblog-export.json"`)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(exp)
	a.auditCurrent(r, "export.download", "export", 0, "", fmt.Sprintf("%d artikel", len(exp.Posts)))
}

type adminPortableData struct {
	Page
	Report string
}

func (a *App) AdminPortable(w http.ResponseWriter, r *http.Request) {
	p := a.page(w, r, "Import / Export — JuGoBlog")
	p.Active = "portable"
	a.render(w, "admin_portable", adminPortableData{Page: p}, http.StatusOK)
}

func (a *App) AdminImport(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(20 << 20); err != nil {
		http.Error(w, "form tidak valid", http.StatusBadRequest)
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "file ekspor wajib diunggah", http.StatusUnprocessableEntity)
		return
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, 20<<20))
	if err != nil {
		a.serverError(w, "baca impor", err)
		return
	}
	var exp portableExport
	if err := json.Unmarshal(raw, &exp); err != nil || exp.Format != "jugoblog-export" {
		http.Error(w, "file bukan ekspor JuGoBlog yang valid", http.StatusUnprocessableEntity)
		return
	}
	created, updated, skipped := 0, 0, 0
	// Kategori & tag dahulu.
	catIDs := map[string]int64{}
	for _, c := range exp.Categories {
		slug, _ := c["slug"].(string)
		name, _ := c["name"].(string)
		desc, _ := c["description"].(string)
		_ = a.Store.SaveCategory(r.Context(), models.Category{Slug: slug, Name: name, Description: desc})
	}
	if cats, err := a.Store.Categories(r.Context()); err == nil {
		for _, c := range cats {
			catIDs[c.Slug] = c.ID
		}
	}
	// Seri dahulu (kartu #63): buat bila belum ada per slug+bahasa.
	for _, sr := range exp.Series {
		slug, _ := sr["slug"].(string)
		title, _ := sr["title"].(string)
		desc, _ := sr["description"].(string)
		lang, _ := sr["language"].(string)
		if slug == "" || title == "" {
			continue
		}
		if _, err := a.Store.SeriesBySlugLang(r.Context(), slug, lang); err != nil {
			_, _ = a.Store.SaveSeries(r.Context(), models.Series{
				Slug: slug, Title: title, Description: desc,
				Language: models.NormalizeLanguage(lang),
			})
		}
	}
	for _, t := range exp.Tags {
		slug, _ := t["slug"].(string)
		name, _ := t["name"].(string)
		_, _ = a.Store.EnsureTagWithSlug(r.Context(), name, slug)
	}
	users, _ := a.Store.Users(r.Context())
	var authorID int64
	if len(users) > 0 {
		authorID = users[0].ID
	}
	if u, ok := a.currentUser(r); ok {
		authorID = u.ID
	}
	for _, rawPost := range exp.Posts {
		get := func(k string) string { s, _ := rawPost[k].(string); return s }
		slug := get("slug")
		lang := models.NormalizeLanguage(get("language"))
		if slug == "" || get("title") == "" {
			skipped++
			continue
		}
		post := models.Post{
			Title: get("title"), Slug: slug, Excerpt: get("excerpt"), ContentHTML: get("content"),
			Status: get("status"), Type: get("type"), Language: lang,
			AuthorID: authorID, CategoryID: catIDs[get("category")],
			FeaturedImageURL: get("featured_image_url"), FeaturedImageAlt: get("featured_alt"),
			MetaTitle: get("meta_title"), MetaDescription: get("meta_description"),
			FocusKeyword: get("focus_keyword"), CanonicalURL: get("canonical_url"),
		}
		if post.Type == "" {
			post.Type = "post"
		}
		if post.Status == "" {
			post.Status = "draft"
		}
		if t, err := time.Parse(time.RFC3339, get("published_at")); err == nil {
			post.PublishedAt = t.In(models.Jakarta)
		}
		if tagList, ok := rawPost["tags"].([]any); ok {
			for _, tv := range tagList {
				if ts, ok := tv.(string); ok {
					if tag, err := a.Store.EnsureTagWithSlug(r.Context(), ts, ts); err == nil {
						post.Tags = append(post.Tags, tag)
					}
				}
			}
		}
		// Seri artikel: hanya bila ekspor memuat kuncinya (ekspor lama
		// tanpa seri tidak melepas relasi seri yang sudah ada).
		if rawSlug, ok := rawPost["series_slug"]; ok {
			post.SeriesSet = true
			if order, ok := rawPost["series_order"].(float64); ok {
				post.SeriesOrder = int(order)
			}
			if slugStr, ok := rawSlug.(string); ok && slugStr != "" {
				if sr, err := a.Store.SeriesBySlugLang(r.Context(), slugStr, lang); err == nil {
					post.SeriesID = sr.ID
				} else {
					post.SeriesSet = false // seri tak dikenal: jangan lepas relasi lama
				}
			}
		}
		// Upsert per slug+bahasa: round-trip tidak menggandakan.
		existing, err := a.Store.PostBySlugLang(r.Context(), slug, lang)
		if err == nil && existing.ID > 0 {
			post.ID = existing.ID
			post.ReviewerID = existing.ReviewerID // penugasan review tidak ikut ekspor/impor
			if post.AuthorID == 0 {
				post.AuthorID = existing.AuthorID
			}
			if _, err := a.Store.SavePost(r.Context(), post); err != nil {
				skipped++
			} else {
				updated++
			}
		} else {
			if _, err := a.Store.SavePost(r.Context(), post); err != nil {
				skipped++
			} else {
				created++
			}
		}
	}
	a.InvalidatePageCache()
	report := fmt.Sprintf("Impor selesai: %d dibuat, %d diperbarui, %d dilewati.", created, updated, skipped)
	a.auditCurrent(r, "import.run", "import", 0, "", report)
	p := a.page(w, r, "Import / Export — JuGoBlog")
	p.Active = "portable"
	a.render(w, "admin_portable", adminPortableData{Page: p, Report: report}, http.StatusOK)
}

// --- PWA ---

func (a *App) Manifest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"name": a.Cfg.SiteTitle, "short_name": a.Cfg.SiteTitle,
		"description": a.Cfg.SiteDescription, "lang": "id",
		"start_url": "/", "scope": "/", "display": "standalone",
		"background_color": "#0b2239", "theme_color": "#0b2239",
		"icons": []map[string]any{
			{"src": "/static/icon.svg", "sizes": "any", "type": "image/svg+xml", "purpose": "any maskable"},
		},
	})
}

func (a *App) OfflinePage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><html lang="id"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Offline — %s</title></head>
<body style="font-family:system-ui;margin:2rem"><h1>Sedang offline</h1><p>Koneksi terputus. Artikel yang sudah pernah dibuka bisa dibaca dari cache; coba muat ulang saat online.</p><p><a href="/">Ke beranda</a></p></body></html>`,
		strings.ReplaceAll(a.Cfg.SiteTitle, "<", ""))
}

package controllers

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/junandia/jugoblog/internal/models"
)

// TokenHash adalah hash SHA-256 token API yang disimpan di api_tokens.
func TokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

type apiPostRequest struct {
	Title           string   `json:"title"`
	Slug            string   `json:"slug"`
	Excerpt         string   `json:"excerpt"`
	Content         string   `json:"content"`
	Type            string   `json:"type"`
	Status          string   `json:"status"`       // draft, pending, approved, scheduled, published
	PublishedAt     string   `json:"published_at"` // RFC3339 atau "2006-01-02 15:04" WIB
	AuthorSlug      string   `json:"author_slug"`
	CategorySlug    string   `json:"category_slug"`
	Tags            []string `json:"tags"`
	MetaTitle       string   `json:"meta_title"`
	MetaDescription string   `json:"meta_description"`
	FocusKeyword    string   `json:"focus_keyword"`
	CanonicalURL    string   `json:"canonical_url"`
	FeaturedImageID int64    `json:"featured_image_id"` // media featured image (wajib lolos SEO untuk approve/jadwal/terbit)
	Language        string   `json:"language"`          // id (default) atau en
	TranslationOfID int64    `json:"translation_of_id"` // id artikel pasangan bahasa lain
	// Seri artikel (kartu #63): pointer supaya update bisa membedakan
	// "tidak diubah" (field absen) vs "lepas dari seri" (slug "").
	SeriesSlug  *string `json:"series_slug"`  // slug seri bahasa artikel; "" = tanpa seri
	SeriesOrder *int    `json:"series_order"` // nomor bagian; 0/absen = akhir seri
}

// applySeriesRequest menerapkan series_slug/series_order request API
// ke post. Slug tak dikenal dalam bahasa artikel = error (seri
// dibuat dulu lewat admin/MCP series_create, pola category_slug).
func (a *App) applySeriesRequest(r *http.Request, post *models.Post, req apiPostRequest) error {
	if req.SeriesSlug == nil && req.SeriesOrder == nil {
		return nil
	}
	post.SeriesSet = true
	if req.SeriesOrder != nil {
		post.SeriesOrder = *req.SeriesOrder
	}
	if req.SeriesSlug == nil {
		return nil // hanya nomor bagian diubah, seri tetap
	}
	slug := models.Slugify(*req.SeriesSlug)
	if slug == "" {
		post.SeriesID = 0
		post.SeriesSlug = ""
		post.SeriesTitle = ""
		return nil
	}
	sr, err := a.Store.SeriesBySlugLang(r.Context(), slug, post.Lang())
	if err != nil {
		return errSeriesSlugUnknown
	}
	post.SeriesID = sr.ID
	post.SeriesSlug = sr.Slug
	post.SeriesTitle = sr.Title
	return nil
}

var errSeriesSlugUnknown = seriesSlugError{}

type seriesSlugError struct{}

func (seriesSlugError) Error() string {
	return "series_slug tidak dikenal untuk bahasa artikel ini"
}

// APICreatePost: POST /api/posts (dan /api/v1/posts) dengan header
// Authorization: Bearer <token>. Dipakai alur publikasi otomatis
// terjadwal. Scope posts:write + RBAC pemilik token ditegakkan sama
// seperti web UI/MCP (temuan pentest H1 19 Des 2026): token author
// hanya membuat draft miliknya sendiri, atribusi dari pemilik token;
// hanya admin/editor (atau token legacy tanpa pemilik) yang bisa
// publish dan menentukan author_slug. Workflow editorial (#61):
// author boleh draft/pending saja; approved/scheduled/published
// dari editor/admin wajib lolos checklist pra-terbit SEO (tanpa
// cek "fail"), sama seperti form admin.
func (a *App) APICreatePost(w http.ResponseWriter, r *http.Request) {
	principal, ok := a.requirePrincipal(w, r, "posts:write")
	if !ok {
		return
	}
	var req apiPostRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSON tidak valid"})
		return
	}
	if strings.TrimSpace(req.Title) == "" || strings.TrimSpace(req.Content) == "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "title dan content wajib"})
		return
	}
	post := models.Post{
		Title: strings.TrimSpace(req.Title), Slug: models.Slugify(req.Slug),
		Excerpt: req.Excerpt, ContentHTML: req.Content, Type: req.Type,
		Status: req.Status, MetaTitle: req.MetaTitle,
		MetaDescription: req.MetaDescription, FocusKeyword: req.FocusKeyword,
		CanonicalURL: req.CanonicalURL,
		Language:     models.NormalizeLanguage(req.Language), TranslationOfID: req.TranslationOfID,
	}
	if post.Slug == "" {
		post.Slug = models.Slugify(post.Title)
	}
	if post.Type == "" {
		post.Type = "post"
	}
	if post.Type != "post" && post.Type != "page" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "type hanya post/page"})
		return
	}
	if post.Status == "" {
		post.Status = "draft"
	}
	if !validPostStatus(post.Status) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "status hanya draft/pending/approved/scheduled/published"})
		return
	}
	if req.PublishedAt != "" {
		t, err := parseAPITime(req.PublishedAt)
		if err != nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "published_at tidak valid"})
			return
		}
		post.PublishedAt = t
	}
	// RBAC pemilik token (H1): author hanya draft/pending miliknya
	// sendiri; approved/scheduled/published/page/author_slug dari
	// request author dipaksa draft/post/dirinya.
	// Admin/editor boleh menentukan author_slug; tanpa itu atribusi
	// ke pemilik token, dan token legacy tanpa pemilik ke admin
	// pertama (kompatibilitas token installer lama).
	if !canManageContent(principal.User) {
		post.AuthorID = principal.User.ID
		post.Status = authorStatus(post.Status)
		post.Type = "post"
		if post.Status == "draft" {
			// Tanggal rencana hanya disimpan untuk pending
			// (kalender editorial); draft author tanpa tanggal.
			post.PublishedAt = time.Time{}
		}
		// Pasangan terjemahan hanya boleh artikel yang bisa diakses.
		if post.TranslationOfID > 0 {
			target, err := a.Store.GetPostAdmin(r.Context(), post.TranslationOfID)
			if err != nil || !canAccessPost(principal.User, target) {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "artikel bukan milik Anda"})
				return
			}
		}
	} else if req.AuthorSlug != "" {
		u, err := a.Store.UserBySlug(r.Context(), req.AuthorSlug)
		if err != nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "author_slug tidak dikenal"})
			return
		}
		post.AuthorID = u.ID
	} else if principal.User.ID > 0 {
		post.AuthorID = principal.User.ID
	} else if users, err := a.Store.Users(r.Context()); err == nil && len(users) > 0 {
		post.AuthorID = users[0].ID
		for _, u := range users {
			if u.Role == "admin" {
				post.AuthorID = u.ID
				break
			}
		}
	}
	if post.Status == "scheduled" && post.PublishedAt.IsZero() {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "scheduled wajib published_at"})
		return
	}
	if req.FeaturedImageID > 0 {
		media, err := a.Store.GetMedia(r.Context(), req.FeaturedImageID)
		if err != nil || !canAccessMedia(principal.User, media) {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "featured_image_id tidak dikenal atau bukan media Anda"})
			return
		}
		post.FeaturedImageID = media.ID
		post.FeaturedImageURL = media.FilePath
		post.FeaturedImageAlt = media.AltText
	}
	// Checklist pra-terbit SEO untuk approved/scheduled/published.
	if err := a.checkPrePublishSEO("", post); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	if req.CategorySlug != "" {
		cats, _ := a.Store.Categories(r.Context())
		for _, c := range cats {
			if c.Slug == req.CategorySlug {
				post.CategoryID = c.ID
			}
		}
		if post.CategoryID == 0 {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "category_slug tidak dikenal"})
			return
		}
	}
	for _, name := range req.Tags {
		if t, err := a.Store.EnsureTag(r.Context(), name); err == nil {
			post.Tags = append(post.Tags, t)
		}
	}
	if err := a.applySeriesRequest(r, &post, req); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	id, err := a.Store.SavePost(r.Context(), post)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	a.InvalidatePageCache()
	a.audit(r, principal.User, "api", "post.create", "post", id, post.Title,
		"via API token, status: "+post.Status+", slug: "+post.Slug)
	post.ID = id
	a.auditWorkflowRequest(r, principal.User, post, "")
	if saved, err := a.Store.GetPostAdmin(r.Context(), id); err == nil {
		post = saved
	}
	a.EmitWebhook(r.Context(), "post.updated", post)
	if post.Status == "published" {
		a.EmitWebhook(r.Context(), "post.published", post)
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": id, "slug": post.Slug, "status": post.Status, "language": post.Lang(),
		"author": post.AuthorSlug, "url": a.absURL(post.URLPath()),
	})
}

func parseAPITime(v string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t.In(models.Jakarta), nil
	}
	return time.ParseInLocation("2006-01-02 15:04", v, models.Jakarta)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

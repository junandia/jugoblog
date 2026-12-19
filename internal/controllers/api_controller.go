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
	Status          string   `json:"status"`       // draft, scheduled, published
	PublishedAt     string   `json:"published_at"` // RFC3339 atau "2006-01-02 15:04" WIB
	AuthorSlug      string   `json:"author_slug"`
	CategorySlug    string   `json:"category_slug"`
	Tags            []string `json:"tags"`
	MetaTitle       string   `json:"meta_title"`
	MetaDescription string   `json:"meta_description"`
	FocusKeyword    string   `json:"focus_keyword"`
	CanonicalURL    string   `json:"canonical_url"`
	Language        string   `json:"language"`          // id (default) atau en
	TranslationOfID int64    `json:"translation_of_id"` // id artikel pasangan bahasa lain
}

// APICreatePost: POST /api/posts dengan header Authorization: Bearer <token>.
// Dipakai alur publikasi otomatis terjadwal.
func (a *App) APICreatePost(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	if token == "" || !a.Store.VerifyAPIToken(r.Context(), TokenHash(token)) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "token tidak valid"})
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
	if post.Status == "" {
		post.Status = "draft"
	}
	if req.PublishedAt != "" {
		t, err := parseAPITime(req.PublishedAt)
		if err != nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "published_at tidak valid"})
			return
		}
		post.PublishedAt = t
	}
	if post.Status == "scheduled" && post.PublishedAt.IsZero() {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "scheduled wajib published_at"})
		return
	}
	// Author: by slug, default user pertama (admin).
	if req.AuthorSlug != "" {
		u, err := a.Store.UserBySlug(r.Context(), req.AuthorSlug)
		if err != nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "author_slug tidak dikenal"})
			return
		}
		post.AuthorID = u.ID
	} else if users, err := a.Store.Users(r.Context()); err == nil && len(users) > 0 {
		post.AuthorID = users[0].ID
		for _, u := range users {
			if u.Role == "admin" {
				post.AuthorID = u.ID
				break
			}
		}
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
	id, err := a.Store.SavePost(r.Context(), post)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	a.InvalidatePageCache()
	a.audit(r, models.User{}, "api", "post.create", "post", id, post.Title,
		"via API token, status: "+post.Status+", slug: "+post.Slug)
	post.ID = id
	a.EmitWebhook(r.Context(), "post.updated", post)
	if post.Status == "published" {
		a.audit(r, models.User{}, "api", "post.publish", "post", id, post.Title, "via API token")
		a.EmitWebhook(r.Context(), "post.published", post)
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": id, "slug": post.Slug, "status": post.Status, "language": post.Lang(),
		"url": a.absURL(post.URLPath()),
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

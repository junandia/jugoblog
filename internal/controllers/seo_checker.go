package controllers

import (
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/seocheck"
)

// SEO checker editor (kartu #43): panel di form artikel menghitung
// skor live di JavaScript lokal; endpoint ini menghitung ulang
// skor yang sama server-side (internal/seocheck) sekaligus memberi
// saran internal link relevan dari artikel terbit lain. Endpoint
// wajib login + CSRF (dibungkus admin() di routes) dan hanya
// membaca data — tidak menyimpan apa pun.

// siteHost host situs sendiri dari SITE_URL, untuk membedakan
// internal link absolut dari tautan keluar di checker.
func (a *App) siteHost() string {
	u, err := url.Parse(a.Cfg.SiteURL)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// seoInputFromPost bahan checker dari artikel tersimpan, untuk
// render awal panel sebelum JavaScript mengambil alih.
func (a *App) seoInputFromPost(post models.Post) seocheck.Input {
	return seocheck.Input{
		Title:           post.Title,
		MetaTitle:       post.MetaTitle,
		Slug:            post.Slug,
		MetaDescription: post.MetaDescription,
		Excerpt:         post.Excerpt,
		FocusKeyword:    post.FocusKeyword,
		ContentHTML:     post.ContentHTML,
		FeaturedImage:   post.FeaturedImageURL != "" || post.FeaturedImageID > 0,
		FeaturedAlt:     post.FeaturedImageAlt,
		SiteHost:        a.siteHost(),
	}
}

type seoSuggestionJSON struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	URL      string `json:"url"` // relatif /slug/ untuk disisipkan ke konten
	Category string `json:"category"`
	Reason   string `json:"reason"`
}

type seoCheckResponse struct {
	seocheck.Result
	Suggestions []seoSuggestionJSON `json:"suggestions"`
}

// SEOCheck menangani POST /admin/seo-check (form-encoded, token
// CSRF di field "csrf" seperti form admin lain).
func (a *App) SEOCheck(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "form tidak valid", http.StatusBadRequest)
		return
	}
	in := seocheck.Input{
		Title:           r.FormValue("title"),
		MetaTitle:       r.FormValue("meta_title"),
		Slug:            r.FormValue("slug"),
		MetaDescription: r.FormValue("meta_description"),
		Excerpt:         r.FormValue("excerpt"),
		FocusKeyword:    r.FormValue("focus_keyword"),
		ContentHTML:     r.FormValue("content"),
		FeaturedImage:   r.FormValue("featured_image") == "1",
		FeaturedAlt:     r.FormValue("featured_alt"),
		SiteHost:        a.siteHost(),
	}
	excludeID, _ := strconv.ParseInt(r.FormValue("exclude_id"), 10, 64)
	categoryID, _ := strconv.ParseInt(r.FormValue("category_id"), 10, 64)
	var tagIDs []int64
	for _, part := range strings.Split(r.FormValue("tag_ids"), ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil && id > 0 {
			tagIDs = append(tagIDs, id)
		}
	}
	query := strings.TrimSpace(in.Title + " " + in.FocusKeyword)
	suggestions, err := a.Store.InternalLinkSuggestionsLang(
		r.Context(), excludeID, categoryID, tagIDs, query, 6, r.FormValue("language"))
	if err != nil {
		log.Printf("seo-check saran internal link: %v", err)
		http.Error(w, "gagal memuat saran internal link", http.StatusInternalServerError)
		return
	}
	resp := seoCheckResponse{
		Result:      seocheck.Analyze(in),
		Suggestions: []seoSuggestionJSON{},
	}
	for _, s := range suggestions {
		resp.Suggestions = append(resp.Suggestions, seoSuggestionJSON{
			ID:       s.Post.ID,
			Title:    s.Post.Title,
			URL:      s.Post.URLPath(),
			Category: s.Post.CategoryName,
			Reason:   s.Reason,
		})
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(resp)
}

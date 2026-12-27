package controllers

import (
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/junandia/jugoblog/internal/models"
)

type mediaData struct {
	Page
	Media  []models.Media
	Report *regenReport // laporan regenerasi varian (kartu #58), nil bila bukan hasil regenerasi
}

// MediaLibrary halaman /admin/media: daftar gambar + upload baru.
func (a *App) MediaLibrary(w http.ResponseWriter, r *http.Request) {
	a.renderMediaLibrary(w, r, nil, "")
}

// renderMediaLibrary me-render halaman media (dengan laporan
// regenerasi bila ada); author hanya melihat media miliknya.
func (a *App) renderMediaLibrary(w http.ResponseWriter, r *http.Request, report *regenReport, errMsg string) {
	user, _ := a.currentUser(r)
	media, err := a.Store.ListMedia(r.Context(), 200)
	if err == nil && !canManageContent(user) {
		own := media[:0]
		for _, m := range media {
			if m.UploadedBy == user.ID {
				own = append(own, m)
			}
		}
		media = own
	}
	if err != nil {
		a.serverError(w, "media library", err)
		return
	}
	page := a.page(w, r, "Media Library — JuGoBlog")
	page.Active = "media"
	page.Error = errMsg
	a.render(w, "admin_media", mediaData{Page: page, Media: media, Report: report}, http.StatusOK)
}

// UploadMedia upload gambar dari media library (file + alt text).
// Turunan WebP + thumbnail dibuat otomatis oleh saveUpload.
func (a *App) UploadMedia(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(6 << 20); err != nil {
		http.Error(w, "form tidak valid", http.StatusBadRequest)
		return
	}
	file, header, err := r.FormFile("media_file")
	if err != nil {
		http.Redirect(w, r, "/admin/media?flash=Pilih+file+gambar+dulu", http.StatusSeeOther)
		return
	}
	defer file.Close()
	if _, _, err := a.saveUpload(r, file, header.Filename, header.Size,
		strings.TrimSpace(r.FormValue("alt_text"))); err != nil {
		page := a.page(w, r, "Media Library — JuGoBlog")
		page.Active = "media"
		page.Error = err.Error()
		media, _ := a.Store.ListMedia(r.Context(), 200)
		if user, ok := a.currentUser(r); ok && !canManageContent(user) {
			own := media[:0]
			for _, m := range media {
				if m.UploadedBy == user.ID {
					own = append(own, m)
				}
			}
			media = own
		}
		a.render(w, "admin_media", mediaData{Page: page, Media: media},
			http.StatusUnprocessableEntity)
		return
	}
	a.InvalidatePageCache()
	http.Redirect(w, r, "/admin/media?flash=Gambar+terupload", http.StatusSeeOther)
}

// UpdateMediaAlt edit alt text inline dari media library.
func (a *App) UpdateMediaAlt(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	media, err := a.Store.GetMedia(r.Context(), id)
	if err != nil {
		a.NotFound(w, r)
		return
	}
	if user, ok := a.currentUser(r); !ok || !canAccessMedia(user, media) {
		forbid(w)
		return
	}
	alt := strings.TrimSpace(r.FormValue("alt_text"))
	if err := a.Store.UpdateMediaAlt(r.Context(), id, alt); err != nil {
		a.serverError(w, "edit alt media", err)
		return
	}
	label := media.FileName
	a.InvalidatePageCache()
	a.auditCurrent(r, "media.alt_update", "media", id, label, "alt: "+alt)
	http.Redirect(w, r, "/admin/media?flash=Alt+text+tersimpan", http.StatusSeeOther)
}

// DeleteMedia menghapus media (form meminta konfirmasi di browser).
// Baris DB dihapus dulu (referensi featured/og lepas via FK SET
// NULL), lalu file lokal original/WebP/thumb dihapus best-effort.
// Media eksternal hasil impor hanya barisnya yang dihapus.
func (a *App) DeleteMedia(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	media, err := a.Store.GetMedia(r.Context(), id)
	if errors.Is(err, models.ErrPostNotFound) {
		a.NotFound(w, r)
		return
	}
	if err != nil {
		a.serverError(w, "hapus media", err)
		return
	}
	if user, ok := a.currentUser(r); !ok || !canAccessMedia(user, media) {
		forbid(w)
		return
	}
	if err := a.Store.DeleteMedia(r.Context(), id); err != nil {
		a.serverError(w, "hapus media", err)
		return
	}
	for _, path := range append([]string{media.FilePath, media.WebPPath, media.ThumbPath},
		variantPathsOf(media)...) {
		a.removeUploadFile(path)
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "media.delete", "media", id, media.FileName, media.FilePath)
	http.Redirect(w, r, "/admin/media?flash=Media+dihapus", http.StatusSeeOther)
}

// removeUploadFile menghapus satu file lokal /uploads/... dengan
// pengaman path traversal; path eksternal/kosong dilewati.
func (a *App) removeUploadFile(urlPath string) {
	if !strings.HasPrefix(urlPath, "/uploads/") {
		return
	}
	rel := strings.TrimPrefix(urlPath, "/uploads/")
	abs := filepath.Join(a.Cfg.UploadDir, filepath.FromSlash(rel))
	root := filepath.Clean(a.Cfg.UploadDir)
	if abs != root && !strings.HasPrefix(abs, root+string(os.PathSeparator)) {
		log.Printf("hapus media: path di luar upload dir ditolak: %s", urlPath)
		return
	}
	if err := os.Remove(abs); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("hapus file media %s: %v", urlPath, err)
	}
}

type revisionData struct {
	Page
	Post     models.Post
	Revision models.PostRevision
}

// ViewRevision halaman lihat satu revisi artikel.
func (a *App) ViewRevision(w http.ResponseWriter, r *http.Request) {
	postID, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	revID, _ := strconv.ParseInt(r.PathValue("revID"), 10, 64)
	post, err := a.Store.GetPostAdmin(r.Context(), postID)
	if err != nil {
		a.NotFound(w, r)
		return
	}
	if user, ok := a.currentUser(r); !ok || !canAccessPost(user, post) {
		forbid(w)
		return
	}
	rev, err := a.Store.GetRevision(r.Context(), postID, revID)
	if err != nil {
		a.NotFound(w, r)
		return
	}
	page := a.page(w, r, "Revisi Artikel — JuGoBlog")
	page.Active = "posts"
	a.render(w, "admin_revision", revisionData{
		Page: page, Post: post, Revision: rev,
	}, http.StatusOK)
}

// RestoreRevision mengembalikan artikel ke revisi pilihan (POST +
// CSRF lewat middleware admin). Keadaan sebelum restore tersimpan
// sebagai revisi baru, jadi restore bisa dibatalkan.
func (a *App) RestoreRevision(w http.ResponseWriter, r *http.Request) {
	postID, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	revID, _ := strconv.ParseInt(r.PathValue("revID"), 10, 64)
	user, _ := a.currentUser(r)
	if !canManageContent(user) {
		forbid(w)
		return
	}
	post, _ := a.Store.GetPostAdmin(r.Context(), postID)
	// Gerbang pra-terbit juga berlaku untuk restore: memulihkan
	// revisi berstatus approved/scheduled/published dari artikel
	// yang belum terbit wajib lolos SEO checker (editor/admin saja
	// yang boleh restore, dicek di atas).
	rev, revErr := a.Store.GetRevision(r.Context(), postID, revID)
	if revErr != nil {
		if errors.Is(revErr, models.ErrPostNotFound) {
			a.NotFound(w, r)
			return
		}
		a.serverError(w, "restore revisi", revErr)
		return
	}
	candidate := post
	candidate.Title, candidate.Excerpt, candidate.ContentHTML = rev.Title, rev.Excerpt, rev.ContentHTML
	candidate.Status = rev.Status
	candidate.MetaTitle, candidate.MetaDescription = rev.MetaTitle, rev.MetaDescription
	candidate.FocusKeyword, candidate.CanonicalURL = rev.FocusKeyword, rev.CanonicalURL
	candidate.FeaturedImageID = rev.FeaturedImageID
	if rev.FeaturedImageID != post.FeaturedImageID {
		candidate.FeaturedImageURL, candidate.FeaturedImageAlt = "", ""
		if rev.FeaturedImageID > 0 {
			if media, err := a.Store.GetMedia(r.Context(), rev.FeaturedImageID); err == nil {
				candidate.FeaturedImageURL, candidate.FeaturedImageAlt = media.FilePath, media.AltText
			}
		}
	}
	if err := a.checkPrePublishSEO(post.Status, candidate); err != nil {
		http.Redirect(w, r, "/admin/posts/"+strconv.FormatInt(postID, 10)+
			"/edit?error="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	if err := a.Store.RestoreRevision(r.Context(), postID, revID, user.ID); err != nil {
		if errors.Is(err, models.ErrPostNotFound) {
			a.NotFound(w, r)
			return
		}
		a.serverError(w, "restore revisi", err)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "post.revision_restore", "post", postID, post.Title,
		"revisi #"+strconv.FormatInt(revID, 10))
	candidate.ID = postID
	a.auditWorkflowRequest(r, user, candidate, post.Status)
	http.Redirect(w, r,
		"/admin/posts/"+strconv.FormatInt(postID, 10)+"/edit?flash=Revisi+dipulihkan",
		http.StatusSeeOther)
}

// variantPathsOf daftar path file varian satu media (untuk hapus).
func variantPathsOf(m models.Media) []string {
	out := make([]string, 0, len(m.Variants))
	for _, v := range m.Variants {
		out = append(out, v.Path)
	}
	return out
}

package controllers

// Seri artikel / jalur belajar (kartu #63): arsip seri publik
// dwibahasa (/seri/{slug}/ dan /en/series/{slug}/), kotak seri di
// halaman artikel (daftar bagian + posisi + prev/next), dan admin
// seri (admin/editor seperti Kategori/Tag; author hanya menetapkan
// seri yang sudah ada dari editor artikelnya sendiri).

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/junandia/jugoblog/internal/models"
)

// seriesBox data kotak seri di halaman artikel.
type seriesBox struct {
	Series   models.Series
	Parts    []models.Post // bagian tampil publik, urut nomor
	Position int           // posisi artikel ini (1-based)
	Prev     *models.Post
	Next     *models.Post
}

// buildSeriesBox menyusun kotak seri untuk artikel yang tampil
// publik. Nil bila artikel tanpa seri atau seri tidak punya bagian
// tampil publik lain yang memuat artikel ini (mis. isolasi
// multi-site menyembunyikan semua bagian lain dan artikel ini
// sendiri tidak ada di daftar karena beda situs — tidak terjadi,
// artikel ini sudah lolos cek situs sebelum render).
func (a *App) buildSeriesBox(r *http.Request, post models.Post) *seriesBox {
	if post.SeriesID == 0 || post.Type != "post" {
		return nil
	}
	sr, err := a.Store.GetSeriesAdmin(r.Context(), post.SeriesID)
	if err != nil {
		return nil
	}
	parts, err := a.Store.SeriesPostsPublic(r.Context(), post.SeriesID)
	if err != nil || len(parts) == 0 {
		return nil
	}
	parts = a.filterPostsForSite(r, parts)
	box := &seriesBox{Series: sr, Parts: parts}
	for i, part := range parts {
		if part.ID == post.ID {
			box.Position = i + 1
			if i > 0 {
				box.Prev = &parts[i-1]
			}
			if i+1 < len(parts) {
				box.Next = &parts[i+1]
			}
			break
		}
	}
	if box.Position == 0 {
		return nil
	}
	return box
}

type seriesArchiveData struct {
	Page
	Series models.Series
	Posts  []models.Post
	Latest []models.Post
}

// SeriesArchive arsip satu seri: bagian urut nomor (bukan tanggal),
// deskripsi seri, label dwibahasa.
func (a *App) SeriesArchive(lang string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lang = models.NormalizeLanguage(lang)
		slug := r.PathValue("slug")
		sr, err := a.Store.SeriesBySlugLang(r.Context(), slug, lang)
		if errors.Is(err, models.ErrPostNotFound) {
			a.NotFound(w, r)
			return
		}
		if err != nil {
			a.serverError(w, "arsip seri", err)
			return
		}
		posts, err := a.Store.SeriesPostsPublic(r.Context(), sr.ID)
		if err != nil {
			a.serverError(w, "arsip seri", err)
			return
		}
		labels := labelsFor(lang)
		p := a.pageLang(w, r, labels.Series+": "+sr.Title+" — "+a.Cfg.SiteTitle, lang)
		p.MetaDescription = sr.Description
		if p.MetaDescription == "" {
			if lang == "en" {
				p.MetaDescription = "Article series " + sr.Title + " on " + a.Cfg.SiteTitle + "."
			} else {
				p.MetaDescription = "Seri artikel " + sr.Title + " di " + a.Cfg.SiteTitle + "."
			}
		}
		p.Canonical = a.absURL(sr.URLPath())
		// Pengalih bahasa ke arsip seri bahasa lain hanya bila seri
		// slug sama benar-benar ada di bahasa itu (tidak mengklaim
		// pasangan yang belum dibuat).
		p.SwitchID, p.SwitchEN = "/", "/en/"
		if lang == "id" {
			p.SwitchID = sr.URLPath()
			if other, err := a.Store.SeriesBySlugLang(r.Context(), slug, "en"); err == nil {
				p.SwitchEN = other.URLPath()
			}
		} else {
			p.SwitchEN = sr.URLPath()
			if other, err := a.Store.SeriesBySlugLang(r.Context(), slug, "id"); err == nil {
				p.SwitchID = other.URLPath()
			}
		}
		p.JSONLD = a.archiveJSONLDFor(sr.Title, p.Canonical, p.MetaDescription, lang)
		a.render(w, "series_archive", seriesArchiveData{
			Page: p, Series: sr,
			Posts:  a.filterPostsForSite(r, posts),
			Latest: a.latestPostsLang(r, "", 5, lang),
		}, http.StatusOK)
	}
}

// --- Admin seri (admin/editor, pola Kategori/Tag) ---

type adminSeriesData struct {
	Page
	Series []models.Series
}

func (a *App) AdminSeries(w http.ResponseWriter, r *http.Request) {
	list, err := a.Store.ListSeries(r.Context(), "")
	if err != nil {
		a.serverError(w, "daftar seri", err)
		return
	}
	p := a.page(w, r, "Seri Artikel — JuGoBlog")
	p.Active = "series"
	a.render(w, "admin_series", adminSeriesData{Page: p, Series: list}, http.StatusOK)
}

func (a *App) AdminCreateSeries(w http.ResponseWriter, r *http.Request) {
	sr := models.Series{
		Title:       strings.TrimSpace(r.FormValue("title")),
		Slug:        strings.TrimSpace(r.FormValue("slug")),
		Language:    models.NormalizeLanguage(r.FormValue("language")),
		Description: strings.TrimSpace(r.FormValue("description")),
	}
	id, err := a.Store.SaveSeries(r.Context(), sr)
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "Duplicate") {
			msg = "Slug seri sudah dipakai seri lain dalam bahasa yang sama."
		}
		http.Redirect(w, r, "/admin/series?error="+strings.ReplaceAll(msg, " ", "+"), http.StatusSeeOther)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "series.create", "series", id, sr.Title, "slug: "+models.Slugify(sr.Slug)+", bahasa: "+sr.Language)
	http.Redirect(w, r, "/admin/series?flash=Seri+tersimpan", http.StatusSeeOther)
}

type adminSeriesEditData struct {
	Page
	Series  models.Series
	Members []models.Post
}

func (a *App) AdminEditSeries(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	sr, err := a.Store.GetSeriesAdmin(r.Context(), id)
	if errors.Is(err, models.ErrPostNotFound) {
		a.NotFound(w, r)
		return
	}
	if err != nil {
		a.serverError(w, "edit seri", err)
		return
	}
	members, _ := a.Store.SeriesMembersAdmin(r.Context(), id)
	p := a.page(w, r, "Edit Seri — JuGoBlog")
	p.Active = "series"
	a.render(w, "admin_series_edit", adminSeriesEditData{
		Page: p, Series: sr, Members: members,
	}, http.StatusOK)
}

func (a *App) AdminSaveSeries(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	sr := models.Series{
		ID:          id,
		Title:       strings.TrimSpace(r.FormValue("title")),
		Slug:        strings.TrimSpace(r.FormValue("slug")),
		Language:    models.NormalizeLanguage(r.FormValue("language")),
		Description: strings.TrimSpace(r.FormValue("description")),
	}
	if _, err := a.Store.SaveSeries(r.Context(), sr); err != nil {
		msg := err.Error()
		if strings.Contains(msg, "Duplicate") {
			msg = "Slug seri sudah dipakai seri lain dalam bahasa yang sama."
		}
		http.Redirect(w, r, "/admin/series/"+strconv.FormatInt(id, 10)+"/edit?error="+strings.ReplaceAll(msg, " ", "+"), http.StatusSeeOther)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "series.update", "series", id, sr.Title, "slug: "+models.Slugify(sr.Slug)+", bahasa: "+sr.Language)
	http.Redirect(w, r, "/admin/series?flash=Seri+tersimpan", http.StatusSeeOther)
}

// AdminSaveSeriesOrder mengatur nomor bagian anggota seri dari form
// urutan (order_{postID}). Nomor sama diperbolehkan; urutan tampil
// lalu tanggal terbit + id.
func (a *App) AdminSaveSeriesOrder(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "form tidak valid", http.StatusBadRequest)
		return
	}
	orders := map[int64]int{}
	for key, vals := range r.Form {
		if !strings.HasPrefix(key, "order_") || len(vals) == 0 {
			continue
		}
		postID, err := strconv.ParseInt(strings.TrimPrefix(key, "order_"), 10, 64)
		if err != nil || postID <= 0 {
			continue
		}
		order, err := strconv.Atoi(strings.TrimSpace(vals[0]))
		if err != nil {
			continue
		}
		orders[postID] = order
	}
	if err := a.Store.SetSeriesOrder(r.Context(), id, orders); err != nil {
		a.serverError(w, "urutan seri", err)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "series.reorder", "series", id, "", strconv.Itoa(len(orders))+" anggota")
	http.Redirect(w, r, "/admin/series/"+strconv.FormatInt(id, 10)+"/edit?flash=Urutan+seri+tersimpan", http.StatusSeeOther)
}

func (a *App) AdminDeleteSeries(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	sr, _ := a.Store.GetSeriesAdmin(r.Context(), id)
	if err := a.Store.DeleteSeries(r.Context(), id); err != nil {
		a.serverError(w, "hapus seri", err)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "series.delete", "series", id, sr.Title, "artikel anggota menjadi tanpa seri")
	http.Redirect(w, r, "/admin/series?flash=Seri+dihapus", http.StatusSeeOther)
}

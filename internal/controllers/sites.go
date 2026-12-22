package controllers

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/junandia/jugoblog/internal/models"
)

var accentRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// effectiveHost host yang menentukan situs (di belakang proxy:
// X-Forwarded-Host pertama). Dipakai currentSite dan kunci cache
// halaman agar cache satu situs tidak disajikan ke situs lain.
func effectiveHost(r *http.Request) string {
	host := r.Host
	if fh := r.Header.Get("X-Forwarded-Host"); fh != "" {
		host = strings.Split(fh, ",")[0]
	}
	return models.NormalizeHost(host)
}

func (a *App) currentSite(r *http.Request) models.Site {
	site, _ := a.Store.SiteByHost(r.Context(), effectiveHost(r))
	return site
}

// filterPostsForSite menerapkan isolasi multi-site pada daftar artikel.
func (a *App) filterPostsForSite(r *http.Request, posts []models.Post) []models.Post {
	site := a.currentSite(r)
	ids, restricted := a.Store.PostIDsForSite(r.Context(), site.ID)
	if !restricted {
		return posts
	}
	var out []models.Post
	for _, p := range posts {
		if ids[p.ID] {
			out = append(out, p)
		}
	}
	return out
}
func (a *App) postVisibleOnSite(r *http.Request, postID int64) bool {
	site := a.currentSite(r)
	ids, restricted := a.Store.PostIDsForSite(r.Context(), site.ID)
	return !restricted || ids[postID]
}

type adminSitesData struct {
	Page
	Sites       []models.Site
	Posts       []models.Post
	Themes      []string
	Theme       string
	Accent      string
	CurrentHost string
}

func (a *App) AdminSites(w http.ResponseWriter, r *http.Request) {
	sites, _ := a.Store.ListSites(r.Context())
	posts, _ := a.Store.ListPostsAdmin(r.Context())
	theme, _ := a.Store.GetSetting(r.Context(), "theme")
	accent, _ := a.Store.GetSetting(r.Context(), "theme_accent")
	p := a.page(w, r, "Tema & Multi-site — JuGoBlog")
	p.Active = "sites"
	a.render(w, "admin_sites", adminSitesData{
		Page: p, Sites: sites, Posts: posts, Themes: models.Themes,
		Theme: models.NormalizeTheme(theme), Accent: accent, CurrentHost: r.Host,
	}, http.StatusOK)
}

func (a *App) AdminSaveTheme(w http.ResponseWriter, r *http.Request) {
	accent := strings.TrimSpace(r.FormValue("accent"))
	if accent != "" && !accentRe.MatchString(accent) {
		http.Error(w, "warna aksen harus format #rrggbb", http.StatusUnprocessableEntity)
		return
	}
	if err := a.Store.SetSettings(r.Context(), map[string]string{
		"theme": models.NormalizeTheme(r.FormValue("theme")), "theme_accent": accent,
	}); err != nil {
		a.serverError(w, "simpan tema", err)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "theme.update", "settings", 0, r.FormValue("theme"), "")
	http.Redirect(w, r, "/admin/sites?flash=Tema+tersimpan", http.StatusSeeOther)
}

func (a *App) AdminSaveSite(w http.ResponseWriter, r *http.Request) {
	accent := strings.TrimSpace(r.FormValue("accent"))
	if accent != "" && !accentRe.MatchString(accent) {
		http.Error(w, "warna aksen harus format #rrggbb", http.StatusUnprocessableEntity)
		return
	}
	host := models.NormalizeHost(r.FormValue("host"))
	if host == "" || strings.ContainsAny(host, " /") {
		http.Error(w, "host situs wajib, contoh: blog2.example.com", http.StatusUnprocessableEntity)
		return
	}
	id, err := a.Store.SaveSite(r.Context(), models.Site{
		Host: host, Name: strings.TrimSpace(r.FormValue("name")),
		Title: strings.TrimSpace(r.FormValue("title")), Description: strings.TrimSpace(r.FormValue("description")),
		Theme: r.FormValue("theme"), Accent: accent, Active: r.FormValue("active") == "1",
	})
	if err != nil {
		a.serverError(w, "simpan situs", err)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "site.save", "site", id, host, "")
	http.Redirect(w, r, "/admin/sites?flash=Situs+tersimpan", http.StatusSeeOther)
}

func (a *App) AdminAssignPostSite(w http.ResponseWriter, r *http.Request) {
	postID, _ := strconv.ParseInt(r.FormValue("post_id"), 10, 64)
	siteID, _ := strconv.ParseInt(r.FormValue("site_id"), 10, 64)
	if err := a.Store.AssignPostSite(r.Context(), postID, siteID, r.FormValue("assign") == "1"); err != nil {
		a.serverError(w, "tugaskan artikel ke situs", err)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "site.assign_post", "site", siteID, "", "post "+strconv.FormatInt(postID, 10))
	http.Redirect(w, r, "/admin/sites?flash=Penugasan+artikel+tersimpan", http.StatusSeeOther)
}

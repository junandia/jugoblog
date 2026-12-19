package controllers

// Halaman admin Redirect manager (/admin/redirects): daftar, tambah,
// edit, hapus redirect 301/302. Validasi format/loop/konflik slug
// ada di models.SaveRedirect; controller ini menampilkan errornya
// apa adanya di form supaya admin tahu persis yang salah.

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/junandia/jugoblog/internal/models"
)

type redirectsData struct {
	Page
	Redirects []models.Redirect
	Form      models.Redirect // nilai form tambah/edit
	Editing   bool
}

func (a *App) renderRedirects(w http.ResponseWriter, r *http.Request, form models.Redirect, editing bool, errMsg string, status int) {
	list, err := a.Store.ListRedirects(r.Context())
	if err != nil {
		a.serverError(w, "daftar redirect", err)
		return
	}
	if form.StatusCode == 0 {
		form.StatusCode = 301
	}
	p := a.page(w, r, "Redirect — JuGoBlog")
	p.Active = "redirects"
	p.Error = errMsg
	a.render(w, "admin_redirects", redirectsData{
		Page: p, Redirects: list, Form: form, Editing: editing,
	}, status)
}

// Redirects daftar redirect + form tambah.
func (a *App) Redirects(w http.ResponseWriter, r *http.Request) {
	a.renderRedirects(w, r, models.Redirect{StatusCode: 301}, false, "", http.StatusOK)
}

// EditRedirectForm form edit satu redirect (daftar tetap tampil).
func (a *App) EditRedirectForm(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	rd, err := a.Store.GetRedirect(r.Context(), id)
	if errors.Is(err, models.ErrRedirectNotFound) {
		a.NotFound(w, r)
		return
	}
	if err != nil {
		a.serverError(w, "edit redirect", err)
		return
	}
	a.renderRedirects(w, r, rd, true, "", http.StatusOK)
}

func redirectFromForm(r *http.Request, id int64) models.Redirect {
	code, _ := strconv.Atoi(r.FormValue("status_code"))
	return models.Redirect{
		ID:         id,
		OldPath:    strings.TrimSpace(r.FormValue("old_path")),
		NewPath:    strings.TrimSpace(r.FormValue("new_path")),
		StatusCode: code,
	}
}

// SaveRedirect menangani tambah (POST /admin/redirects) dan edit
// (POST /admin/redirects/{id}/edit).
func (a *App) SaveRedirect(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	form := redirectFromForm(r, id)
	savedID, err := a.Store.SaveRedirect(r.Context(), form)
	if err != nil {
		a.renderRedirects(w, r, form, id > 0, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	a.InvalidateRedirects()
	detail := form.OldPath + " -> " + form.NewPath + " (" + strconv.Itoa(form.StatusCode) + ")"
	if id == 0 {
		a.auditCurrent(r, "redirect.create", "redirect", savedID, form.OldPath, detail)
		http.Redirect(w, r, "/admin/redirects?flash=Redirect+ditambah", http.StatusSeeOther)
	} else {
		a.auditCurrent(r, "redirect.update", "redirect", savedID, form.OldPath, detail)
		http.Redirect(w, r, "/admin/redirects?flash=Redirect+diperbarui", http.StatusSeeOther)
	}
}

// DeleteRedirect menghapus satu redirect (POST + CSRF + konfirmasi
// di browser lewat data-confirm).
func (a *App) DeleteRedirect(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	existing, _ := a.Store.GetRedirect(r.Context(), id)
	if err := a.Store.DeleteRedirect(r.Context(), id); err != nil {
		a.serverError(w, "hapus redirect", err)
		return
	}
	a.InvalidateRedirects()
	a.auditCurrent(r, "redirect.delete", "redirect", id, existing.OldPath,
		existing.OldPath+" -> "+existing.NewPath)
	http.Redirect(w, r, "/admin/redirects?flash=Redirect+dihapus", http.StatusSeeOther)
}

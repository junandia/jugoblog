// Package views me-render template HTML (View pada MVC).
// Template di-embed ke binary, jadi deploy cukup satu file executable.
package views

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"net/http"
	"strings"
)

//go:embed templates/*.html
var templatesFS embed.FS

// Views menampung template yang sudah di-parse per halaman.
type Views struct {
	pages map[string]*template.Template
}

// New mem-parse layout + tiap halaman.
func New() (*Views, error) {
	pages := []string{
		"home", "post", "archive", "notfound",
		"login", "admin_dashboard", "admin_posts", "admin_post_form",
		"admin_post_delete", "admin_taxonomy",
	}
	funcs := template.FuncMap{
		// safeHTML me-render isi artikel HTML bersih dari editor/impor WP.
		// Isi hanya bisa ditulis admin/API ber-token, bukan publik.
		"safeHTML": func(s string) template.HTML { return template.HTML(s) },
		"join":     strings.Join,
	}
	v := &Views{pages: make(map[string]*template.Template, len(pages))}
	for _, page := range pages {
		t, err := template.New(page).Funcs(funcs).ParseFS(templatesFS,
			"templates/layout.html",
			"templates/"+page+".html",
		)
		if err != nil {
			return nil, fmt.Errorf("parse template %s: %w", page, err)
		}
		v.pages[page] = t
	}
	return v, nil
}

// Render menampilkan halaman dengan data dari controller dan status HTTP.
func (v *Views) Render(w http.ResponseWriter, page string, data any, status int) error {
	t, ok := v.pages[page]
	if !ok {
		return fmt.Errorf("template %q tidak ditemukan", page)
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout", data); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, err := buf.WriteTo(w)
	return err
}

// Package views me-render template HTML (View pada MVC).
// Template di-embed ke binary, jadi deploy cukup satu file executable.
package views

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"net/http"
)

//go:embed templates/*.html
var templatesFS embed.FS

// Views menampung template yang sudah di-parse per halaman.
type Views struct {
	pages map[string]*template.Template
}

// New mem-parse layout + tiap halaman. Tambah halaman baru:
// buat templates/<nama>.html lalu daftarkan namanya di daftar pages.
func New() (*Views, error) {
	pages := []string{"home", "post", "notfound"}
	v := &Views{pages: make(map[string]*template.Template, len(pages))}
	for _, page := range pages {
		t, err := template.ParseFS(templatesFS,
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

// Render menampilkan halaman dengan data dari controller dan status HTTP
// yang diminta (200 untuk halaman normal, 404 untuk halaman tidak ada).
// Hasil render ditampung dulu di buffer supaya status dan header tidak
// terkirim setengah bila template error di tengah jalan.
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

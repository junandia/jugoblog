// Package views me-render template HTML (View pada MVC).
// Template di-embed ke binary, jadi deploy cukup satu file executable.
//
// Tiga layout, masing-masing mendefinisikan template "layout":
//   - layout.html       frontend berita publik (CSS custom Junandia)
//   - admin_layout.html panel admin AdminLTE 3.2 (sidebar + topbar)
//   - login_layout.html halaman login AdminLTE (tanpa sidebar)
package views

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/junandia/jugoblog/internal/version"
)

//go:embed templates/*.html
var templatesFS embed.FS

// Views menampung template yang sudah di-parse per halaman.
type Views struct {
	pages map[string]*template.Template
}

var namaBulan = []string{"", "Januari", "Februari", "Maret", "April", "Mei",
	"Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}

var namaHari = []string{"Minggu", "Senin", "Selasa", "Rabu", "Kamis",
	"Jumat", "Sabtu"}

// TanggalID memformat tanggal bahasa Indonesia: "17 Desember 2026".
func TanggalID(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return fmt.Sprintf("%d %s %d", t.Day(), namaBulan[int(t.Month())], t.Year())
}

// HariTanggalID memformat "Kamis, 17 Desember 2026".
func HariTanggalID(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return namaHari[int(t.Weekday())] + ", " + TanggalID(t)
}

// New mem-parse layout yang sesuai + tiap halaman.
func New() (*Views, error) {
	pages := map[string]string{ // halaman -> file layout
		"home": "layout", "post": "layout", "archive": "layout",
		"notfound":          "layout",
		"search":            "layout",
		"login":             "login_layout",
		"login_2fa":         "login_layout",
		"install":           "install_layout",
		"admin_dashboard":   "admin_layout",
		"admin_posts":       "admin_layout",
		"admin_post_form":   "admin_layout",
		"admin_post_delete": "admin_layout",
		"admin_taxonomy":    "admin_layout",
		"admin_system":      "admin_layout",
		"admin_media":       "admin_layout",
		"admin_revision":    "admin_layout",
		"admin_profile":     "admin_layout",
		"admin_audit":       "admin_layout",
		"admin_redirects":   "admin_layout",
		"admin_monitoring":  "admin_layout",
	}
	funcs := template.FuncMap{
		// safeHTML me-render isi artikel HTML bersih dari editor/impor WP.
		// Isi hanya bisa ditulis admin/API ber-token, bukan publik.
		"safeHTML": func(s string) template.HTML { return template.HTML(s) },
		"join":     strings.Join,
		"versi":    version.Current,
		"tanggal":  TanggalID,
		"tanggalWaktu": func(t time.Time) string {
			if t.IsZero() {
				return ""
			}
			return TanggalID(t) + " " + t.Format("15:04") + " WIB"
		},
		"statusLabel": func(s string) string {
			switch s {
			case "published":
				return "Terbit"
			case "scheduled":
				return "Terjadwal"
			case "draft":
				return "Draft"
			default:
				return s
			}
		},
		"statusClass": func(s string) string {
			switch s {
			case "published":
				return "badge-success"
			case "scheduled":
				return "badge-warning"
			default:
				return "badge-secondary"
			}
		},
		"inisial": func(s string) string {
			s = strings.TrimSpace(s)
			if s == "" {
				return "J"
			}
			return strings.ToUpper(s[:1])
		},
	}
	v := &Views{pages: make(map[string]*template.Template, len(pages))}
	for page, layout := range pages {
		t, err := template.New(page).Funcs(funcs).ParseFS(templatesFS,
			"templates/"+layout+".html",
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

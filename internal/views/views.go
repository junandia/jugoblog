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

	"github.com/junandia/jugoblog/internal/htmlsanitize"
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

var namaBulanEN = []string{"", "January", "February", "March", "April", "May",
	"June", "July", "August", "September", "October", "November", "December"}

var namaHariEN = []string{"Sunday", "Monday", "Tuesday", "Wednesday",
	"Thursday", "Friday", "Saturday"}

// TanggalEN memformat tanggal Inggris: "17 December 2026".
func TanggalEN(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return fmt.Sprintf("%d %s %d", t.Day(), namaBulanEN[int(t.Month())], t.Year())
}

// HariTanggalEN memformat "Thursday, 17 December 2026".
func HariTanggalEN(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return namaHariEN[int(t.Weekday())] + ", " + TanggalEN(t)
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
		"series_archive":         "layout",
		"notfound":               "layout",
		"search":                 "layout",
		"login":                  "login_layout",
		"login_2fa":              "login_layout",
		"install":                "install_layout",
		"admin_dashboard":        "admin_layout",
		"admin_posts":            "admin_layout",
		"admin_post_form":        "admin_layout",
		"admin_post_delete":      "admin_layout",
		"admin_taxonomy":         "admin_layout",
		"admin_series":           "admin_layout",
		"admin_series_edit":      "admin_layout",
		"admin_system":           "admin_layout",
		"admin_media":            "admin_layout",
		"admin_revision":         "admin_layout",
		"admin_profile":          "admin_layout",
		"admin_audit":            "admin_layout",
		"admin_redirects":        "admin_layout",
		"admin_monitoring":       "admin_layout",
		"admin_users":            "admin_layout",
		"admin_user_form":        "admin_layout",
		"admin_comments":         "admin_layout",
		"admin_analytics":        "admin_layout",
		"admin_content_audit":    "admin_layout",
		"admin_link_monitor":     "admin_layout",
		"admin_search_insights":  "admin_layout",
		"admin_affiliate":        "admin_layout",
		"admin_indexnow":         "admin_layout",
		"admin_calendar":         "admin_layout",
		"admin_newsletter":       "admin_layout",
		"admin_sites":            "admin_layout",
		"admin_customize":        "admin_layout",
		"admin_membership":       "admin_layout",
		"admin_api":              "admin_layout",
		"admin_portable":         "admin_layout",
		"admin_products":         "admin_layout",
		"form_page":              "layout",
		"admin_forms":            "admin_layout",
		"admin_form_edit":        "admin_layout",
		"admin_form_submissions": "admin_layout",
		"products":               "layout",
		"donation":               "layout",
		"membership":             "layout",
	}
	funcs := template.FuncMap{
		// safeHTML me-render isi artikel setelah sanitasi allowlist
		// (temuan pentest A1 19 Des 2026). Sanitasi di render menutup
		// juga baris lama di database yang tersimpan sebelum sanitasi
		// saat simpan ada; jangan pernah kembalikan HTML mentah di sini.
		"safeHTML": func(s string) template.HTML {
			return template.HTML(htmlsanitize.Clean(s))
		},
		"join":    strings.Join,
		"versi":   version.Current,
		"tanggal": TanggalID,
		"tanggalLang": func(lang string, t time.Time) string {
			if lang == "en" {
				return TanggalEN(t)
			}
			return TanggalID(t)
		},
		"tanggalWaktuLang": func(lang string, t time.Time) string {
			if t.IsZero() {
				return ""
			}
			if lang == "en" {
				return TanggalEN(t) + " " + t.Format("15:04") + " WIB"
			}
			return TanggalID(t) + " " + t.Format("15:04") + " WIB"
		},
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
			case "approved":
				return "Disetujui"
			case "pending":
				return "Menunggu Review"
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
			case "approved":
				return "badge-primary"
			case "pending":
				return "badge-info"
			default:
				return "badge-secondary"
			}
		},
		"rupiah": func(n int64) string {
			neg := n < 0
			if neg {
				n = -n
			}
			s := fmt.Sprintf("%d", n)
			var out []byte
			for i, c := range []byte(s) {
				if i > 0 && (len(s)-i)%3 == 0 {
					out = append(out, '.')
				}
				out = append(out, c)
			}
			if neg {
				return "-Rp" + string(out)
			}
			return "Rp" + string(out)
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

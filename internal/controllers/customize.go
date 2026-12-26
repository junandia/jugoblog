package controllers

import (
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/junandia/jugoblog/internal/htmlsanitize"
	"github.com/junandia/jugoblog/internal/models"
)

const maxCustomCSS = 50_000
const maxCustomHTML = 20_000

var cssURLRe = regexp.MustCompile(`(?i)url\(\s*['"]?\s*([^)'"]+)`)

// sanitizeCustomCSS menolak konstruksi CSS berbahaya. CSS admin tetap
// tidak boleh memuat sumber eksternal atau menjalankan script.
func sanitizeCustomCSS(css string) (string, error) {
	if len(css) > maxCustomCSS {
		return "", fmt.Errorf("CSS tambahan maksimal %d KB", maxCustomCSS/1000)
	}
	low := strings.ToLower(css)
	for _, bad := range []string{"@import", "expression(", "javascript:", "vbscript:", "behavior:", "-moz-binding", "</style", "<script"} {
		if strings.Contains(low, bad) {
			return "", fmt.Errorf("CSS mengandung konstruksi terlarang: %s", bad)
		}
	}
	for _, m := range cssURLRe.FindAllStringSubmatch(css, -1) {
		u := strings.TrimSpace(strings.ToLower(m[1]))
		if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "//") {
			return "", fmt.Errorf("url() eksternal tidak diizinkan di CSS tambahan")
		}
		if strings.HasPrefix(u, "data:") && !strings.HasPrefix(u, "data:image/") {
			return "", fmt.Errorf("data URI selain gambar tidak diizinkan di CSS tambahan")
		}
	}
	return css, nil
}

func (a *App) renderCustomHTML(r *http.Request, p *Page, raw string) template.HTML {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	repl := strings.NewReplacer(
		"{{site_title}}", html.EscapeString(p.SiteTitle),
		"{{site_description}}", html.EscapeString(p.SiteDescription),
		"{{year}}", fmt.Sprint(p.Year),
		"{{lang}}", html.EscapeString(p.Lang),
		"{{home_url}}", html.EscapeString(p.LangPrefix+"/"),
	)
	return template.HTML(htmlsanitize.CleanCustom(repl.Replace(raw)))
}

func (a *App) loadCustomization(r *http.Request, p *Page) {
	if css, err := a.Store.GetSetting(r.Context(), "custom_css"); err == nil {
		if clean, err := sanitizeCustomCSS(css); err == nil {
			p.CustomCSS = template.CSS(clean)
		}
	}
	for key, dst := range map[string]*template.HTML{
		"custom_header_html": &p.CustomHeader, "custom_footer_html": &p.CustomFooter,
		"custom_body_end_html": &p.CustomBodyEnd,
	} {
		if v, err := a.Store.GetSetting(r.Context(), key); err == nil {
			*dst = a.renderCustomHTML(r, p, v)
		}
	}
}

type customizeData struct {
	Page
	CSS, HeaderHTML, FooterHTML, BodyEndHTML string
	Theme                                    string
	History                                  []cssVersion
}
type cssVersion struct {
	At  string `json:"at"`
	CSS string `json:"css"`
}

func (a *App) AdminCustomize(w http.ResponseWriter, r *http.Request) {
	get := func(k string) string { v, _ := a.Store.GetSetting(r.Context(), k); return v }
	var hist []cssVersion
	_ = json.Unmarshal([]byte(get("custom_css_history")), &hist)
	p := a.page(w, r, "Editor CSS & HTML — JuGoBlog")
	p.Active = "customize"
	a.render(w, "admin_customize", customizeData{Page: p, CSS: get("custom_css"),
		HeaderHTML: get("custom_header_html"), FooterHTML: get("custom_footer_html"),
		BodyEndHTML: get("custom_body_end_html"), Theme: p.Theme, History: hist}, http.StatusOK)
}

func parseCustomizeForm(r *http.Request) (map[string]string, error) {
	css, err := sanitizeCustomCSS(r.FormValue("custom_css"))
	if err != nil {
		return nil, err
	}
	vals := map[string]string{"custom_css": css}
	for form, key := range map[string]string{
		"custom_header_html": "custom_header_html", "custom_footer_html": "custom_footer_html",
		"custom_body_end_html": "custom_body_end_html",
	} {
		v := r.FormValue(form)
		if len(v) > maxCustomHTML {
			return nil, fmt.Errorf("%s maksimal %d KB", form, maxCustomHTML/1000)
		}
		vals[key] = v
	}
	return vals, nil
}

func (a *App) AdminSaveCustomize(w http.ResponseWriter, r *http.Request) {
	vals, err := parseCustomizeForm(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	// Riwayat 5 versi CSS sebelumnya.
	if old, _ := a.Store.GetSetting(r.Context(), "custom_css"); old != "" && old != vals["custom_css"] {
		var hist []cssVersion
		h, _ := a.Store.GetSetting(r.Context(), "custom_css_history")
		_ = json.Unmarshal([]byte(h), &hist)
		hist = append([]cssVersion{{At: time.Now().In(models.Jakarta).Format("2006-01-02 15:04"), CSS: old}}, hist...)
		if len(hist) > 5 {
			hist = hist[:5]
		}
		b, _ := json.Marshal(hist)
		vals["custom_css_history"] = string(b)
	}
	if err := a.Store.SetSettings(r.Context(), vals); err != nil {
		a.serverError(w, "simpan kustomisasi", err)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "customize.update", "settings", 0, "CSS/HTML kustom", "")
	http.Redirect(w, r, "/admin/customize?flash=Kustomisasi+tersimpan+dan+langsung+terapan", http.StatusSeeOther)
}

func (a *App) AdminResetCustomize(w http.ResponseWriter, r *http.Request) {
	vals := map[string]string{"custom_css": "", "custom_header_html": "", "custom_footer_html": "", "custom_body_end_html": ""}
	if err := a.Store.SetSettings(r.Context(), vals); err != nil {
		a.serverError(w, "reset kustomisasi", err)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "customize.reset", "settings", 0, "CSS/HTML kustom", "")
	http.Redirect(w, r, "/admin/customize?flash=Kustomisasi+direset+ke+bawaan", http.StatusSeeOther)
}

// AdminCustomizePreview: pratinjau mandiri tanpa menyimpan.
func (a *App) AdminCustomizePreview(w http.ResponseWriter, r *http.Request) {
	vals, err := parseCustomizeForm(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	p := a.page(w, r, "Pratinjau kustomisasi")
	p.CustomCSS = template.CSS(vals["custom_css"])
	p.CustomHeader = a.renderCustomHTML(r, &p, vals["custom_header_html"])
	p.CustomFooter = a.renderCustomHTML(r, &p, vals["custom_footer_html"])
	p.CustomBodyEnd = a.renderCustomHTML(r, &p, vals["custom_body_end_html"])
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><html lang="id"><head><meta charset="utf-8"><title>Pratinjau</title><link rel="stylesheet" href="/static/css/app.css"><style>%s</style></head>
<body class="theme-%s"><header class="masthead"><div class="container masthead-inner"><span class="logo-text">%s</span></div></header>
%s<main class="container main"><article class="card"><div class="card-body"><h3 class="card-title">Contoh judul artikel</h3><p class="meta">Pratinjau tema + CSS/HTML kustom (belum disimpan)</p><p>Isi contoh untuk melihat pengaruh CSS tambahan.</p><a class="btn-primary" href="#">Tombol contoh</a></div></article></main>%s<footer class="site-footer"><div class="container">Footer contoh</div></footer>%s</body></html>`,
		p.CustomCSS, p.Theme, html.EscapeString(p.SiteTitle), p.CustomHeader, p.CustomFooter, p.CustomBodyEnd)
}

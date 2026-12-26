package controllers

// Form kontak + form builder ringan (kartu #59).
//
// Publik: /kontak/ (form bawaan, juga /en/contact/) dan
// /form/{slug}/ untuk form buatan admin. Kiriman divalidasi server
// per tipe field, disimpan sebagai salinan di admin, lalu
// diteruskan ke email admin lewat SMTP existing (Reply-To =
// email pengirim bila ada field email). SMTP belum diatur bukan
// alasan menolak kiriman: salinan tetap tersimpan dan status
// email dicatat jujur di inbox admin.
//
// Anti-spam berlapis: honeypot field tersembunyi, rate-limit per
// hash IP (5 kiriman / 10 menit, semua form), dan captcha
// Cloudflare Turnstile OPSIONAL yang hanya aktif bila admin
// mengisi site key + secret key miliknya sendiri di admin.
// Tanpa kunci, tidak ada script/layanan eksternal yang dimuat.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/junandia/jugoblog/internal/models"
)

// turnstileVerifyURL endpoint verifikasi Turnstile (var agar test
// bisa mengarahkannya ke server lokal).
var turnstileVerifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

const (
	formRateLimitMax    = 5
	formRateLimitWindow = 10  // menit
	formRetentionDef    = 180 // hari, bila setting kosong
)

// formAnswer satu jawaban kiriman, terurut sesuai field form.
type formAnswer struct {
	Label string `json:"label"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

var formNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,59}$`)
var formSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,99}$`)

// slugifyForm mengubah judul menjadi slug form sederhana.
func slugifyForm(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastDash = false
		case !lastDash && b.Len() > 0:
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 100 {
		out = strings.Trim(out[:100], "-")
	}
	return out
}

// validateFormAnswers memvalidasi nilai kiriman terhadap definisi
// field. Mengembalikan jawaban terurut + daftar pesan error
// (kosong = valid). Murni, tanpa database, agar mudah diuji.
func validateFormAnswers(fields []models.FormField, values map[string]string) ([]formAnswer, []string) {
	var answers []formAnswer
	var errs []string
	for _, f := range fields {
		v := strings.TrimSpace(values[f.Name])
		label := f.Label
		if label == "" {
			label = f.Name
		}
		if f.FieldType == "checkbox" {
			// Checkbox persetujuan: wajib = harus dicentang.
			if v == "1" || strings.EqualFold(v, "ya") || strings.EqualFold(v, "on") {
				v = "Ya"
			} else {
				v = ""
			}
			if f.Required && v == "" {
				errs = append(errs, label+" wajib dicentang.")
			}
			answers = append(answers, formAnswer{Label: label, Name: f.Name, Value: v})
			continue
		}
		if v == "" {
			if f.Required {
				errs = append(errs, label+" wajib diisi.")
			}
			answers = append(answers, formAnswer{Label: label, Name: f.Name, Value: ""})
			continue
		}
		maxLen := 500
		if f.FieldType == "textarea" {
			maxLen = 5000
		}
		if len([]rune(v)) > maxLen {
			errs = append(errs, fmt.Sprintf("%s terlalu panjang (maks %d karakter).", label, maxLen))
		}
		switch f.FieldType {
		case "email":
			if _, err := mail.ParseAddress(v); err != nil {
				errs = append(errs, label+" harus alamat email yang valid.")
			}
		case "url":
			u, err := url.Parse(v)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				errs = append(errs, label+" harus URL http/https yang valid.")
			}
		case "number":
			if _, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", "."), 64); err != nil {
				errs = append(errs, label+" harus berupa angka.")
			}
		case "date":
			if _, err := time.Parse("2006-01-02", v); err != nil {
				errs = append(errs, label+" harus tanggal yang valid.")
			}
		case "tel":
			if len(v) < 6 || len(v) > 25 {
				errs = append(errs, label+" harus nomor telepon yang valid.")
			}
		case "select", "radio":
			ok := false
			for _, opt := range f.OptionList() {
				if v == opt {
					ok = true
					break
				}
			}
			if !ok {
				errs = append(errs, label+" harus salah satu pilihan yang tersedia.")
			}
		}
		answers = append(answers, formAnswer{Label: label, Name: f.Name, Value: v})
	}
	return answers, errs
}

// captchaConfig konfigurasi Turnstile dari settings admin.
func (a *App) captchaConfig(ctx context.Context) (siteKey, secret string, enabled bool) {
	siteKey, _ = a.Store.GetSetting(ctx, "form_turnstile_site_key")
	secret, _ = a.Store.GetSetting(ctx, "form_turnstile_secret_key")
	on, _ := a.Store.GetSetting(ctx, "form_captcha_enabled")
	// Captcha hanya aktif bila admin mengaktifkannya DAN kedua
	// kunci miliknya terisi; selain itu form jalan tanpa captcha.
	return siteKey, secret, on == "1" && siteKey != "" && secret != ""
}

// verifyTurnstile memeriksa token captcha ke Cloudflare.
func verifyTurnstile(ctx context.Context, secret, token, remoteIP string) error {
	if token == "" {
		return fmt.Errorf("captcha belum diselesaikan")
	}
	form := url.Values{"secret": {secret}, "response": {token}}
	if remoteIP != "" {
		form.Set("remoteip", remoteIP)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		turnstileVerifyURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("verifikasi captcha gagal: %w", err)
	}
	defer resp.Body.Close()
	var out struct {
		Success bool `json:"success"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return fmt.Errorf("respons captcha tidak terbaca")
	}
	if !out.Success {
		return fmt.Errorf("captcha tidak valid, coba lagi")
	}
	return nil
}

// formRetentionDays retensi kiriman dari setting (default 180 hari).
func (a *App) formRetentionDays(ctx context.Context) int {
	v, _ := a.Store.GetSetting(ctx, "form_retention_days")
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n <= 0 {
		return formRetentionDef
	}
	return n
}

// purgeOldFormSubmissions menghapus kiriman lewat retensi; dipanggil
// ticker jobs berkala. Diam saja bila database belum siap.
func (a *App) purgeOldFormSubmissions(ctx context.Context) {
	if a.Store == nil || a.Store.DB == nil {
		return
	}
	if n, err := a.Store.PurgeFormSubmissions(ctx, a.formRetentionDays(ctx)); err == nil && n > 0 {
		log.Printf("retensi form: %d kiriman lama dihapus", n)
	}
}

type publicFormData struct {
	Page
	Form        models.Form
	Action      string
	Errors      []string
	Sent        bool
	CaptchaKey  string // site key Turnstile; kosong = tanpa captcha
	SubmitLabel string
	ThanksTitle string
}

// renderPublicForm menampilkan halaman form publik (atau halaman
// terima kasih bila sent).
func (a *App) renderPublicForm(w http.ResponseWriter, r *http.Request, form models.Form, lang, action string, errs []string, sent bool, status int) {
	title := form.Title
	if lang == "en" && form.IsSystem {
		title = "Contact Us"
	}
	p := a.pageLang(w, r, title+" — "+a.Cfg.SiteTitle, lang)
	p.MetaDescription = form.Description
	if p.MetaDescription == "" {
		p.MetaDescription = title + " — " + a.Cfg.SiteTitle
	}
	p.Canonical = a.absURL(action)
	if form.IsSystem {
		p.SwitchID = "/kontak/"
		p.SwitchEN = "/en/contact/"
		p.AltURLs = []altURL{
			{Hreflang: "id", URL: a.absURL("/kontak/")},
			{Hreflang: "en", URL: a.absURL("/en/contact/")},
			{Hreflang: "x-default", URL: a.absURL("/kontak/")},
		}
	}
	siteKey, _, captchaOn := a.captchaConfig(r.Context())
	if !captchaOn {
		siteKey = ""
	} else {
		// CSP global tetap ketat (script-src 'self'); hanya
		// halaman form bercaptcha yang mengizinkan script/frame
		// Turnstile dari Cloudflare.
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; img-src 'self' https: data:; style-src 'self' 'unsafe-inline'; "+
				"script-src 'self' https://challenges.cloudflare.com; "+
				"frame-src https://challenges.cloudflare.com; object-src 'none'; "+
				"frame-ancestors 'self'; base-uri 'self'; form-action 'self'")
	}
	submit, thanks := "Kirim", "Terima kasih!"
	if lang == "en" {
		submit, thanks = "Send", "Thank you!"
	}
	a.render(w, "form_page", publicFormData{
		Page: p, Form: form, Action: action, Errors: errs, Sent: sent,
		CaptchaKey: siteKey, SubmitLabel: submit, ThanksTitle: thanks,
	}, status)
}

// ContactPage halaman kontak bawaan (id /kontak/, en /en/contact/).
func (a *App) ContactPage(lang string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		form, err := a.Store.FormBySlug(r.Context(), models.ContactFormSlug)
		if err != nil || !form.IsActive {
			a.NotFound(w, r)
			return
		}
		action := "/kontak/"
		if models.NormalizeLanguage(lang) == "en" {
			action = "/en/contact/"
		}
		a.renderPublicForm(w, r, form, lang, action, nil,
			r.URL.Query().Get("terkirim") == "1", http.StatusOK)
	}
}

// PublicFormPage halaman form buatan admin /form/{slug}/.
func (a *App) PublicFormPage(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	if slug == models.ContactFormSlug {
		http.Redirect(w, r, "/kontak/", http.StatusMovedPermanently)
		return
	}
	form, err := a.Store.FormBySlug(r.Context(), slug)
	if err != nil || !form.IsActive {
		a.NotFound(w, r)
		return
	}
	a.renderPublicForm(w, r, form, "id", "/form/"+slug+"/", nil,
		r.URL.Query().Get("terkirim") == "1", http.StatusOK)
}

// SubmitContactForm menerima kiriman form kontak bawaan.
func (a *App) SubmitContactForm(lang string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		action := "/kontak/"
		if models.NormalizeLanguage(lang) == "en" {
			action = "/en/contact/"
		}
		a.submitForm(w, r, models.ContactFormSlug, lang, action)
	}
}

// SubmitPublicForm menerima kiriman form buatan admin.
func (a *App) SubmitPublicForm(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	a.submitForm(w, r, slug, "id", "/form/"+slug+"/")
}

func (a *App) submitForm(w http.ResponseWriter, r *http.Request, slug, lang, action string) {
	form, err := a.Store.FormBySlug(r.Context(), slug)
	if err != nil || !form.IsActive {
		a.NotFound(w, r)
		return
	}
	// Honeypot: manusia tidak melihat field "website"; bot yang
	// mengisinya dijawab seolah berhasil tanpa menyimpan apa pun.
	if strings.TrimSpace(r.FormValue("website")) != "" {
		http.Redirect(w, r, action+"?terkirim=1", http.StatusSeeOther)
		return
	}
	ipHash := clientIPHash(r)
	if a.Store.RecentFormSubmissionsByIP(r.Context(), ipHash,
		formRateLimitWindow) >= formRateLimitMax {
		a.renderPublicForm(w, r, form, lang, action,
			[]string{"Terlalu banyak kiriman dari jaringan ini. Coba lagi beberapa menit lagi."},
			false, http.StatusTooManyRequests)
		return
	}
	values := map[string]string{}
	for _, f := range form.Fields {
		values[f.Name] = r.FormValue("field_" + f.Name)
	}
	answers, errs := validateFormAnswers(form.Fields, values)
	if _, secret, captchaOn := a.captchaConfig(r.Context()); captchaOn {
		if err := verifyTurnstile(r.Context(), secret,
			r.FormValue("cf-turnstile-response"), clientIP(r)); err != nil {
			errs = append(errs, "Verifikasi captcha gagal. Selesaikan captcha lalu kirim lagi.")
		}
	}
	if len(errs) > 0 {
		for i := range form.Fields {
			form.Fields[i].Value = values[form.Fields[i].Name]
		}
		a.renderPublicForm(w, r, form, lang, action, errs, false, http.StatusUnprocessableEntity)
		return
	}
	name, email, subject := "", "", ""
	for _, ans := range answers {
		switch ans.Name {
		case "nama", "name":
			name = ans.Value
		case "email":
			email = ans.Value
		case "subjek", "subject":
			subject = ans.Value
		}
	}
	if email == "" {
		for _, f := range form.Fields {
			if f.FieldType == "email" {
				email = values[f.Name]
				break
			}
		}
	}
	raw, _ := json.Marshal(answers)
	ua := r.UserAgent()
	if len(ua) > 255 {
		ua = ua[:255]
	}
	id, err := a.Store.CreateFormSubmission(r.Context(), models.FormSubmission{
		FormID: form.ID, Data: string(raw),
		SubmitterName: truncate(name, 200), SubmitterEmail: truncate(email, 200),
		IPHash: ipHash, UserAgent: ua,
	})
	if err != nil {
		a.serverError(w, "simpan kiriman form", err)
		return
	}
	// Teruskan ke email admin. Gagal kirim tidak menggagalkan
	// kiriman: salinan sudah tersimpan, alasannya dicatat.
	notify := strings.TrimSpace(form.NotifyEmail)
	if notify == "" {
		notify, _ = a.Store.GetSetting(r.Context(), "form_notify_email")
		notify = strings.TrimSpace(notify)
	}
	if notify == "" {
		notify = a.settingOrEnv(r.Context(), "smtp_from", "SMTP_FROM")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Kiriman baru dari form \"%s\" di %s.\n\n", form.Title, a.Cfg.SiteTitle)
	for _, ans := range answers {
		fmt.Fprintf(&b, "%s: %s\n", ans.Label, ans.Value)
	}
	fmt.Fprintf(&b, "\nSalinan tersimpan di admin: %s\n", a.absURL("/admin/forms/submissions"))
	mailSubject := "[" + a.Cfg.SiteTitle + "] " + form.Title
	if subject != "" {
		mailSubject += ": " + subject
	}
	if notify == "" {
		_ = a.Store.MarkFormSubmissionEmail(r.Context(), id, false,
			"email tujuan notifikasi belum diatur (Formulir → Pengaturan)")
	} else if err := a.sendMailSMTPReplyTo(r.Context(), notify, email, mailSubject, b.String()); err != nil {
		log.Printf("notifikasi form %s ke %s gagal: %v", form.Slug, notify, err)
		_ = a.Store.MarkFormSubmissionEmail(r.Context(), id, false, err.Error())
	} else {
		_ = a.Store.MarkFormSubmissionEmail(r.Context(), id, true, "")
	}
	a.audit(r, models.User{}, "publik", "form.submit", "form", form.ID, form.Title,
		"kiriman #"+strconv.FormatInt(id, 10))
	http.Redirect(w, r, action+"?terkirim=1", http.StatusSeeOther)
}

// --- Admin ---

type adminFormsData struct {
	Page
	Forms         []models.Form
	NotifyEmail   string
	RetentionDays int
	CaptchaOn     bool
	CaptchaKey    string
	HasCaptchaKey bool
	HasSMTP       bool
}

func (a *App) AdminForms(w http.ResponseWriter, r *http.Request) {
	forms, err := a.Store.ListForms(r.Context())
	if err != nil {
		a.serverError(w, "admin formulir", err)
		return
	}
	p := a.page(w, r, "Formulir — JuGoBlog")
	p.Active = "forms"
	notify, _ := a.Store.GetSetting(r.Context(), "form_notify_email")
	siteKey, secret, captchaOn := a.captchaConfig(r.Context())
	a.render(w, "admin_forms", adminFormsData{
		Page: p, Forms: forms, NotifyEmail: notify,
		RetentionDays: a.formRetentionDays(r.Context()),
		CaptchaOn:     captchaOn, CaptchaKey: siteKey,
		HasCaptchaKey: secret != "",
		HasSMTP:       a.settingOrEnv(r.Context(), "smtp_host", "SMTP_HOST") != "",
	}, http.StatusOK)
}

func (a *App) AdminFormSettings(w http.ResponseWriter, r *http.Request) {
	notify := strings.TrimSpace(r.FormValue("notify_email"))
	if notify != "" {
		if _, err := mail.ParseAddress(notify); err != nil {
			http.Redirect(w, r, "/admin/forms?error=Email+tujuan+notifikasi+tidak+valid", http.StatusSeeOther)
			return
		}
	}
	retention, err := strconv.Atoi(strings.TrimSpace(r.FormValue("retention_days")))
	if err != nil || retention < 1 || retention > 3650 {
		http.Redirect(w, r, "/admin/forms?error=Retensi+harus+1-3650+hari", http.StatusSeeOther)
		return
	}
	vals := map[string]string{
		"form_notify_email":       notify,
		"form_retention_days":     strconv.Itoa(retention),
		"form_turnstile_site_key": strings.TrimSpace(r.FormValue("turnstile_site_key")),
		"form_captcha_enabled":    "0",
	}
	if r.FormValue("captcha_enabled") == "1" {
		vals["form_captcha_enabled"] = "1"
	}
	if v := strings.TrimSpace(r.FormValue("turnstile_secret_key")); v != "" {
		vals["form_turnstile_secret_key"] = v
	}
	if err := a.Store.SetSettings(r.Context(), vals); err != nil {
		a.serverError(w, "pengaturan formulir", err)
		return
	}
	a.auditCurrent(r, "form.settings", "settings", 0, "formulir", "")
	http.Redirect(w, r, "/admin/forms?flash=Pengaturan+formulir+tersimpan", http.StatusSeeOther)
}

// AdminSaveForm membuat/mengubah form dari halaman daftar (buat)
// atau halaman edit (ubah).
func (a *App) AdminSaveForm(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	title := strings.TrimSpace(r.FormValue("title"))
	slug := slugifyForm(r.FormValue("slug"))
	if slug == "" {
		slug = slugifyForm(title)
	}
	notify := strings.TrimSpace(r.FormValue("notify_email"))
	if title == "" || slug == "" || !formSlugRe.MatchString(slug) {
		http.Redirect(w, r, "/admin/forms?error=Judul+dan+slug+form+wajib+valid", http.StatusSeeOther)
		return
	}
	if reservedSlugs[slug] && slug != models.ContactFormSlug {
		http.Redirect(w, r, "/admin/forms?error=Slug+tersebut+dipakai+sistem", http.StatusSeeOther)
		return
	}
	if notify != "" {
		if _, err := mail.ParseAddress(notify); err != nil {
			http.Redirect(w, r, "/admin/forms?error=Email+tujuan+form+tidak+valid", http.StatusSeeOther)
			return
		}
	}
	newID, err := a.Store.SaveForm(r.Context(), models.Form{
		ID: id, Slug: slug, Title: title,
		Description:    strings.TrimSpace(r.FormValue("description")),
		NotifyEmail:    notify,
		SuccessMessage: strings.TrimSpace(r.FormValue("success_message")),
		IsActive:       r.FormValue("is_active") == "1",
	})
	if err != nil {
		http.Redirect(w, r, "/admin/forms?error="+url.QueryEscape("Gagal menyimpan form (slug mungkin sudah dipakai): "+err.Error()), http.StatusSeeOther)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "form.save", "form", newID, title, slug)
	http.Redirect(w, r, "/admin/forms/"+strconv.FormatInt(newID, 10)+"/edit?flash=Form+tersimpan", http.StatusSeeOther)
}

func (a *App) AdminDeleteForm(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	form, err := a.Store.FormByID(r.Context(), id)
	if err != nil {
		http.Redirect(w, r, "/admin/forms?error=Form+tidak+ditemukan", http.StatusSeeOther)
		return
	}
	if form.IsSystem {
		http.Redirect(w, r, "/admin/forms?error=Form+kontak+bawaan+tidak+bisa+dihapus,+nonaktifkan+saja", http.StatusSeeOther)
		return
	}
	if err := a.Store.DeleteForm(r.Context(), id); err != nil {
		a.serverError(w, "hapus form", err)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "form.delete", "form", id, form.Title, form.Slug)
	http.Redirect(w, r, "/admin/forms?flash=Form+dihapus", http.StatusSeeOther)
}

type adminFormEditData struct {
	Page
	Form       models.Form
	FieldTypes []string
	PublicURL  string
}

func (a *App) AdminEditForm(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	form, err := a.Store.FormByID(r.Context(), id)
	if err != nil {
		http.Redirect(w, r, "/admin/forms?error=Form+tidak+ditemukan", http.StatusSeeOther)
		return
	}
	p := a.page(w, r, "Edit Formulir — JuGoBlog")
	p.Active = "forms"
	publicURL := "/form/" + form.Slug + "/"
	if form.IsSystem {
		publicURL = "/kontak/"
	}
	a.render(w, "admin_form_edit", adminFormEditData{
		Page: p, Form: form, FieldTypes: models.FormFieldTypes, PublicURL: publicURL,
	}, http.StatusOK)
}

// AdminSaveFormField menambah (field_id kosong/0) atau mengubah field.
func (a *App) AdminSaveFormField(w http.ResponseWriter, r *http.Request) {
	formID, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	fieldID, _ := strconv.ParseInt(r.FormValue("field_id"), 10, 64)
	back := "/admin/forms/" + strconv.FormatInt(formID, 10) + "/edit"
	name := strings.ToLower(strings.TrimSpace(r.FormValue("name")))
	label := strings.TrimSpace(r.FormValue("label"))
	if label == "" {
		label = name
	}
	if name == "" {
		name = strings.ReplaceAll(slugifyForm(label), "-", "_")
	}
	if !formNameRe.MatchString(name) || label == "" {
		http.Redirect(w, r, back+"?error=Nama+field+harus+huruf+kecil%2Fangka%2Fgaris+bawah+dan+label+wajib", http.StatusSeeOther)
		return
	}
	fieldType := models.NormalizeFormFieldType(r.FormValue("field_type"))
	options := strings.TrimSpace(r.FormValue("options"))
	if (fieldType == "select" || fieldType == "radio") && options == "" {
		http.Redirect(w, r, back+"?error=Field+pilihan+wajib+punya+opsi+(satu+per+baris)", http.StatusSeeOther)
		return
	}
	sortOrder, _ := strconv.Atoi(r.FormValue("sort_order"))
	if _, err := a.Store.SaveFormField(r.Context(), models.FormField{
		ID: fieldID, FormID: formID, Name: name, Label: label,
		FieldType: fieldType, Placeholder: strings.TrimSpace(r.FormValue("placeholder")),
		HelpText: strings.TrimSpace(r.FormValue("help_text")), Options: options,
		Required: r.FormValue("required") == "1", SortOrder: sortOrder,
	}); err != nil {
		http.Redirect(w, r, back+"?error="+url.QueryEscape("Gagal menyimpan field (nama mungkin sudah dipakai di form ini): "+err.Error()), http.StatusSeeOther)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "form.field_save", "form", formID, label, name)
	http.Redirect(w, r, back+"?flash=Field+tersimpan", http.StatusSeeOther)
}

func (a *App) AdminDeleteFormField(w http.ResponseWriter, r *http.Request) {
	formID, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	fieldID, _ := strconv.ParseInt(r.PathValue("fieldID"), 10, 64)
	if err := a.Store.DeleteFormField(r.Context(), formID, fieldID); err != nil {
		a.serverError(w, "hapus field form", err)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "form.field_delete", "form", formID, "", strconv.FormatInt(fieldID, 10))
	http.Redirect(w, r, "/admin/forms/"+strconv.FormatInt(formID, 10)+"/edit?flash=Field+dihapus", http.StatusSeeOther)
}

type adminSubmissionView struct {
	models.FormSubmission
	Answers []formAnswer
}

type adminFormSubmissionsData struct {
	Page
	Forms       []models.Form
	Submissions []adminSubmissionView
	FormID      int64
	Status      string
	Retention   int
}

func decodeAnswers(raw string) []formAnswer {
	var out []formAnswer
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func (a *App) AdminFormSubmissions(w http.ResponseWriter, r *http.Request) {
	formID, _ := strconv.ParseInt(r.URL.Query().Get("form"), 10, 64)
	status := r.URL.Query().Get("status")
	subs, err := a.Store.ListFormSubmissions(r.Context(), formID, status, 200)
	if err != nil {
		a.serverError(w, "inbox kiriman form", err)
		return
	}
	forms, _ := a.Store.ListForms(r.Context())
	views := make([]adminSubmissionView, 0, len(subs))
	for _, s := range subs {
		views = append(views, adminSubmissionView{FormSubmission: s, Answers: decodeAnswers(s.Data)})
	}
	p := a.page(w, r, "Kiriman Formulir — JuGoBlog")
	p.Active = "forms"
	a.render(w, "admin_form_submissions", adminFormSubmissionsData{
		Page: p, Forms: forms, Submissions: views, FormID: formID,
		Status: status, Retention: a.formRetentionDays(r.Context()),
	}, http.StatusOK)
}

// AdminFormSubmissionAction: tandai dibaca/belum, hapus satu, atau
// hapus semua yang lewat retensi (action=purge, id diabaikan).
func (a *App) AdminFormSubmissionAction(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	action := r.FormValue("action")
	back := "/admin/forms/submissions"
	switch action {
	case "read", "new":
		if err := a.Store.SetFormSubmissionStatus(r.Context(), id, action); err != nil {
			a.serverError(w, "tandai kiriman form", err)
			return
		}
		a.auditCurrent(r, "form.submission_"+action, "form_submission", id, "", "")
		http.Redirect(w, r, back+"?flash=Kiriman+diperbarui", http.StatusSeeOther)
	case "delete":
		if err := a.Store.DeleteFormSubmission(r.Context(), id); err != nil {
			a.serverError(w, "hapus kiriman form", err)
			return
		}
		a.auditCurrent(r, "form.submission_delete", "form_submission", id, "", "")
		http.Redirect(w, r, back+"?flash=Kiriman+dihapus", http.StatusSeeOther)
	case "purge":
		days := a.formRetentionDays(r.Context())
		n, err := a.Store.PurgeFormSubmissions(r.Context(), days)
		if err != nil {
			a.serverError(w, "retensi kiriman form", err)
			return
		}
		a.auditCurrent(r, "form.submission_purge", "form_submission", 0, "",
			fmt.Sprintf("%d kiriman > %d hari dihapus", n, days))
		http.Redirect(w, r, back+"?flash="+url.QueryEscape(
			fmt.Sprintf("%d kiriman lebih tua dari %d hari dihapus", n, days)), http.StatusSeeOther)
	default:
		http.Error(w, "aksi tidak dikenal", http.StatusBadRequest)
	}
}

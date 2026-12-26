package controllers_test

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/controllers"
	"github.com/junandia/jugoblog/internal/database"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/routes"
	"github.com/junandia/jugoblog/internal/views"
)

// Integrasi kartu #59: form kontak bawaan + form builder +
// anti-spam (honeypot, rate-limit, captcha opsional) + inbox
// admin + retensi. SMTP adalah server lokal test; captcha hanya
// diuji jalur token kosong (tanpa layanan eksternal).
// Gate JUGOBLOG_TEST_FORMS=1, DB_NAME wajib mengandung "test".
func TestFormsIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_FORMS") != "1" {
		t.Skip("JUGOBLOG_TEST_FORMS != 1")
	}
	cfg := config.Load()
	if !strings.Contains(cfg.DBName, "test") {
		t.Fatalf("DB_NAME %q tidak mengandung 'test'", cfg.DBName)
	}
	ctx := context.Background()
	db, err := database.Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) int64 {
		res, err := db.ExecContext(ctx, q, args...)
		if err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	exec(`DELETE FROM form_submissions WHERE submitter_email LIKE 'frm-%'`)
	exec(`DELETE FROM forms WHERE slug LIKE 'frm-%'`)
	exec(`DELETE FROM users WHERE username LIKE 'frm%'`)

	// --- SMTP lokal palsu ---
	var mailMu sync.Mutex
	var mails []string
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				r := bufio.NewReader(conn)
				_, _ = io.WriteString(conn, "220 localhost SMTP uji\r\n")
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					verb := strings.ToUpper(strings.Fields(line + " ")[0])
					switch verb {
					case "EHLO", "HELO":
						_, _ = io.WriteString(conn, "250 localhost\r\n")
					case "DATA":
						_, _ = io.WriteString(conn, "354 akhiri dengan titik\r\n")
						var data strings.Builder
						for {
							l, err := r.ReadString('\n')
							if err != nil {
								return
							}
							if l == ".\r\n" {
								break
							}
							data.WriteString(l)
						}
						mailMu.Lock()
						mails = append(mails, data.String())
						mailMu.Unlock()
						_, _ = io.WriteString(conn, "250 terkirim\r\n")
					case "QUIT":
						_, _ = io.WriteString(conn, "221 sampai jumpa\r\n")
						return
					default:
						_, _ = io.WriteString(conn, "250 OK\r\n")
					}
				}
			}(conn)
		}
	}()
	t.Setenv("SMTP_HOST", "127.0.0.1")
	t.Setenv("SMTP_PORT", strconv.Itoa(ln.Addr().(*net.TCPAddr).Port))
	t.Setenv("SMTP_USER", "")
	t.Setenv("SMTP_PASSWORD", "")
	t.Setenv("SMTP_FROM", "blog@test.local")

	store := models.NewStore(db)
	_ = store.SetSettings(ctx, map[string]string{
		"installed_at":            "2026-12-27",
		"form_notify_email":       "admin@test.local",
		"form_retention_days":     "180",
		"form_captcha_enabled":    "0",
		"form_turnstile_site_key": "",
	})
	adminID := exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role,is_active)
		VALUES ('frmadmin','frmadmin@test.local','x','Admin FRM','frmadmin','admin',1)`)
	authorID := exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role,is_active)
		VALUES ('frmauthor','frmauthor@test.local','x','Author FRM','frmauthor','author',1)`)
	adminSID := strings.Repeat("f", 64)
	authorSID := strings.Repeat("a", 64)
	exec(`DELETE FROM sessions WHERE id IN (?,?)`, adminSID, authorSID)
	if err := store.CreateSession(ctx, adminSID, adminID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateSession(ctx, authorSID, authorID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	vw, err := views.New()
	if err != nil {
		t.Fatal(err)
	}
	app := controllers.NewApp(vw, store, cfg)
	srv := httptest.NewServer(routes.New(app))
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	csrf := &http.Cookie{Name: "jugoblog_csrf", Value: "token-csrf-frm"}
	adminCookie := &http.Cookie{Name: "jugoblog_session", Value: adminSID}
	authorCookie := &http.Cookie{Name: "jugoblog_session", Value: authorSID}

	do := func(method, path string, form url.Values, cookies ...*http.Cookie) (int, string, string) {
		var body io.Reader
		if form != nil {
			if form.Get("csrf") == "" {
				form.Set("csrf", "token-csrf-frm")
			}
			body = strings.NewReader(form.Encode())
		}
		req, _ := http.NewRequest(method, srv.URL+path, body)
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		req.AddCookie(csrf)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw), resp.Header.Get("Location")
	}
	subCount := func(where string) int {
		var n int
		if err := db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM form_submissions WHERE `+where).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// --- Halaman kontak bawaan ID + EN, tanpa captcha eksternal ---
	code, body, _ := do(http.MethodGet, "/kontak/", nil)
	if code != 200 || !strings.Contains(body, `name="field_nama"`) ||
		!strings.Contains(body, `name="website"`) ||
		strings.Contains(body, "challenges.cloudflare.com") {
		t.Fatalf("GET /kontak/ = %d, field/honeypot/captcha tidak sesuai", code)
	}
	if code, body, _ = do(http.MethodGet, "/en/contact/", nil); code != 200 ||
		!strings.Contains(body, "Contact Us") {
		t.Fatalf("GET /en/contact/ = %d", code)
	}

	// --- Kiriman kontak valid: tersimpan + email admin + Reply-To ---
	before := subCount(`submitter_email='frm-budi@test.local'`)
	code, _, loc := do(http.MethodPost, "/kontak/", url.Values{
		"field_nama": {"Budi FRM"}, "field_email": {"frm-budi@test.local"},
		"field_subjek": {"Tanya FRM"}, "field_pesan": {"Halo, ini pesan uji FRM."},
	})
	if code != http.StatusSeeOther || !strings.Contains(loc, "terkirim=1") {
		t.Fatalf("POST /kontak/ valid = %d Location %q", code, loc)
	}
	if got := subCount(`submitter_email='frm-budi@test.local'`); got != before+1 {
		t.Fatalf("kiriman kontak tidak tersimpan: %d -> %d", before, got)
	}
	var emailSent bool
	if err := db.QueryRowContext(ctx, `SELECT email_sent FROM form_submissions
		WHERE submitter_email='frm-budi@test.local' ORDER BY id DESC LIMIT 1`).Scan(&emailSent); err != nil {
		t.Fatal(err)
	}
	mailMu.Lock()
	mailText := strings.Join(mails, "\n---\n")
	mailMu.Unlock()
	if !emailSent || !strings.Contains(mailText, "To: admin@test.local") ||
		!strings.Contains(mailText, "Reply-To: frm-budi@test.local") ||
		!strings.Contains(mailText, "pesan uji FRM") {
		t.Fatalf("email notifikasi kontak salah (sent=%v):\n%s", emailSent, mailText)
	}
	if code, body, _ = do(http.MethodGet, "/kontak/?terkirim=1", nil); code != 200 ||
		!strings.Contains(body, "Terima kasih") {
		t.Fatalf("halaman terima kasih = %d", code)
	}

	// --- Honeypot: seolah berhasil, tidak tersimpan ---
	code, _, loc = do(http.MethodPost, "/kontak/", url.Values{
		"website": {"http://spam.example"}, "field_nama": {"Bot"},
		"field_email": {"frm-bot@test.local"}, "field_subjek": {"Spam"},
		"field_pesan": {"spam"},
	})
	if code != http.StatusSeeOther || subCount(`submitter_email='frm-bot@test.local'`) != 0 {
		t.Fatalf("honeypot = %d Location %q, kiriman bot ikut tersimpan", code, loc)
	}

	// --- Validasi server: email jelek + pesan kosong = 422 ---
	code, body, _ = do(http.MethodPost, "/kontak/", url.Values{
		"field_nama": {"Budi"}, "field_email": {"bukan-email"},
		"field_subjek": {"X"}, "field_pesan": {""},
	})
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, "wajib diisi") {
		t.Fatalf("validasi kontak = %d, mau 422 + pesan error", code)
	}

	// --- RBAC: author tidak boleh membuka inbox data pribadi ---
	if code, _, _ = do(http.MethodGet, "/admin/forms", nil, authorCookie); code != http.StatusForbidden {
		t.Fatalf("author GET /admin/forms = %d, mau 403", code)
	}
	if code, body, _ = do(http.MethodGet, "/admin/forms", nil, adminCookie); code != 200 ||
		!strings.Contains(body, "Hubungi Kami") {
		t.Fatalf("admin GET /admin/forms = %d", code)
	}

	// --- Builder: buat form + field select/checkbox lewat admin ---
	code, _, loc = do(http.MethodPost, "/admin/forms", url.Values{
		"title": {"Pendaftaran FRM"}, "slug": {"frm-daftar"}, "is_active": {"1"},
		"success_message": {"Pendaftaran FRM diterima."},
	}, adminCookie)
	if code != http.StatusSeeOther || !strings.Contains(loc, "/edit") {
		t.Fatalf("buat form = %d Location %q", code, loc)
	}
	var formID int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM forms WHERE slug='frm-daftar'`).Scan(&formID); err != nil {
		t.Fatal(err)
	}
	editPath := "/admin/forms/" + strconv.FormatInt(formID, 10)
	for _, f := range []url.Values{
		{"label": {"Nama"}, "name": {"nama"}, "field_type": {"text"}, "required": {"1"}, "sort_order": {"1"}},
		{"label": {"Email"}, "name": {"email"}, "field_type": {"email"}, "required": {"1"}, "sort_order": {"2"}},
		{"label": {"Paket"}, "name": {"paket"}, "field_type": {"select"}, "required": {"1"}, "sort_order": {"3"}, "options": {"Basic\nPro"}},
		{"label": {"Setuju syarat"}, "name": {"setuju"}, "field_type": {"checkbox"}, "required": {"1"}, "sort_order": {"4"}},
	} {
		if code, _, _ = do(http.MethodPost, editPath+"/fields", f, adminCookie); code != http.StatusSeeOther {
			t.Fatalf("tambah field %v = %d", f.Get("name"), code)
		}
	}
	if code, body, _ = do(http.MethodGet, "/form/frm-daftar/", nil); code != 200 ||
		!strings.Contains(body, "Pendaftaran FRM") || !strings.Contains(body, "Basic") {
		t.Fatalf("GET /form/frm-daftar/ = %d", code)
	}
	// Opsi di luar daftar ditolak server.
	code, _, _ = do(http.MethodPost, "/form/frm-daftar/", url.Values{
		"field_nama": {"Sari"}, "field_email": {"frm-sari@test.local"},
		"field_paket": {"Enterprise"}, "field_setuju": {"1"},
	})
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("opsi select tidak valid = %d, mau 422", code)
	}
	// Kiriman valid form buatan.
	code, _, loc = do(http.MethodPost, "/form/frm-daftar/", url.Values{
		"field_nama": {"Sari FRM"}, "field_email": {"frm-sari@test.local"},
		"field_paket": {"Pro"}, "field_setuju": {"1"},
	})
	if code != http.StatusSeeOther || subCount(`submitter_email='frm-sari@test.local'`) != 1 {
		t.Fatalf("kiriman form buatan = %d Location %q", code, loc)
	}
	if code, body, _ = do(http.MethodGet, "/form/frm-daftar/?terkirim=1", nil); code != 200 ||
		!strings.Contains(body, "Pendaftaran FRM diterima") {
		t.Fatalf("terima kasih form buatan = %d", code)
	}

	// --- Captcha opsional: aktif hanya dengan kunci admin ---
	_ = store.SetSettings(ctx, map[string]string{
		"form_captcha_enabled":      "1",
		"form_turnstile_site_key":   "sitekey-uji-frm",
		"form_turnstile_secret_key": "secret-uji-frm",
	})
	if code, body, _ = do(http.MethodGet, "/kontak/", nil); code != 200 ||
		!strings.Contains(body, "sitekey-uji-frm") ||
		!strings.Contains(body, "challenges.cloudflare.com/turnstile") {
		t.Fatalf("captcha aktif tidak tampil di /kontak/ = %d", code)
	}
	code, body, _ = do(http.MethodPost, "/kontak/", url.Values{
		"field_nama": {"Budi"}, "field_email": {"frm-captcha@test.local"},
		"field_subjek": {"X"}, "field_pesan": {"tanpa token captcha"},
	})
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, "captcha") ||
		subCount(`submitter_email='frm-captcha@test.local'`) != 0 {
		t.Fatalf("kiriman tanpa token captcha = %d, mau 422 tanpa tersimpan", code)
	}
	_ = store.SetSettings(ctx, map[string]string{"form_captcha_enabled": "0"})

	// --- Rate-limit: 5 kiriman/10 menit per hash IP ---
	// Sudah 2 kiriman tersimpan dari IP ini (kontak + form buatan);
	// 3 lagi lolos, berikutnya 429.
	for i := 0; i < 3; i++ {
		code, _, _ = do(http.MethodPost, "/form/frm-daftar/", url.Values{
			"field_nama": {"Uji"}, "field_email": {"frm-rate@test.local"},
			"field_paket": {"Basic"}, "field_setuju": {"1"},
		})
		if code != http.StatusSeeOther {
			t.Fatalf("kiriman rate-limit ke-%d = %d, mau 303", i+1, code)
		}
	}
	code, _, _ = do(http.MethodPost, "/form/frm-daftar/", url.Values{
		"field_nama": {"Uji"}, "field_email": {"frm-rate@test.local"},
		"field_paket": {"Basic"}, "field_setuju": {"1"},
	})
	if code != http.StatusTooManyRequests {
		t.Fatalf("kiriman melewati rate-limit = %d, mau 429", code)
	}

	// --- Inbox admin: tampil, tandai dibaca, hapus, retensi ---
	if code, body, _ = do(http.MethodGet, "/admin/forms/submissions", nil, adminCookie); code != 200 ||
		!strings.Contains(body, "frm-budi@test.local") ||
		!strings.Contains(body, "email terkirim") {
		t.Fatalf("inbox admin = %d", code)
	}
	var subID int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM form_submissions
		WHERE submitter_email='frm-budi@test.local' ORDER BY id DESC LIMIT 1`).Scan(&subID); err != nil {
		t.Fatal(err)
	}
	actionPath := "/admin/forms/submissions/" + strconv.FormatInt(subID, 10) + "/action"
	if code, _, _ = do(http.MethodPost, actionPath, url.Values{"action": {"read"}}, adminCookie); code != http.StatusSeeOther {
		t.Fatalf("tandai dibaca = %d", code)
	}
	var status string
	if err := db.QueryRowContext(ctx, `SELECT status FROM form_submissions WHERE id=?`, subID).Scan(&status); err != nil || status != "read" {
		t.Fatalf("status kiriman = %q err=%v", status, err)
	}
	// Kiriman tua lewat retensi lalu purge dari admin.
	oldID := exec(`INSERT INTO form_submissions (form_id,data,submitter_email,created_at)
		VALUES (?,'[]','frm-lama@test.local', NOW() - INTERVAL 200 DAY)`, formID)
	if code, _, _ = do(http.MethodPost, "/admin/forms/submissions/0/action",
		url.Values{"action": {"purge"}}, adminCookie); code != http.StatusSeeOther {
		t.Fatalf("purge retensi = %d", code)
	}
	if subCount(`id=`+strconv.FormatInt(oldID, 10)) != 0 {
		t.Fatal("kiriman lewat retensi tidak terhapus")
	}
	if code, _, _ = do(http.MethodPost, actionPath, url.Values{"action": {"delete"}}, adminCookie); code != http.StatusSeeOther {
		t.Fatalf("hapus kiriman = %d", code)
	}
	if subCount(`id=`+strconv.FormatInt(subID, 10)) != 0 {
		t.Fatal("kiriman tidak terhapus dari inbox")
	}
}

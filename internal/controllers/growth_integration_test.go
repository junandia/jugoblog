package controllers_test

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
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

// Integrasi sisa checklist kartu #42 (newsletter double opt-in +
// unsubscribe + campaign terjadwal + share terjadwal via webhook),
// #45 (isolasi multi-site dua host) dan #46 (paywall sebagian
// artikel). SMTP dan penerima webhook adalah server lokal test;
// tidak ada layanan eksternal yang disentuh. Urutan request sengaja
// menguji kebocoran cache: member aktif membuka artikel premium
// sebelum tamu, dan homepage situs utama dibuka sebelum situs kedua.
// Gate JUGOBLOG_TEST_GROWTH=1, DB_NAME wajib mengandung "test".
func TestGrowthIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_GROWTH") != "1" {
		t.Skip("JUGOBLOG_TEST_GROWTH != 1")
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
	// Bersihkan sisa run sebelumnya (urutan aman terhadap FK).
	exec(`DELETE FROM social_shares WHERE text LIKE 'GRW%'`)
	exec(`DELETE FROM newsletter_campaigns WHERE subject LIKE 'GRW%'`)
	exec(`DELETE FROM newsletter_subscribers WHERE email LIKE 'grw-%'`)
	exec(`DELETE FROM membership_orders WHERE member_id IN (SELECT id FROM members WHERE email LIKE 'grw-%')`)
	exec(`DELETE FROM member_sessions WHERE member_id IN (SELECT id FROM members WHERE email LIKE 'grw-%')`)
	exec(`DELETE FROM members WHERE email LIKE 'grw-%'`)
	exec(`DELETE FROM membership_plans WHERE slug LIKE 'grw-%'`)
	exec(`DELETE FROM post_paywall WHERE post_id IN (SELECT id FROM posts WHERE slug LIKE 'grw-%')`)
	exec(`DELETE FROM post_sites WHERE post_id IN (SELECT id FROM posts WHERE slug LIKE 'grw-%')
		OR site_id IN (SELECT id FROM sites WHERE host LIKE 'grw-%')`)
	exec(`DELETE FROM sites WHERE host LIKE 'grw-%'`)
	exec(`DELETE FROM posts WHERE slug LIKE 'grw-%'`)
	exec(`DELETE FROM categories WHERE slug LIKE 'grw-%'`)
	exec(`DELETE FROM users WHERE username LIKE 'grw%'`)

	// --- Server SMTP lokal palsu (tanpa auth) ---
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
					case "MAIL", "RCPT", "RSET":
						_, _ = io.WriteString(conn, "250 OK\r\n")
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
	smtpPort := ln.Addr().(*net.TCPAddr).Port
	t.Setenv("SMTP_HOST", "127.0.0.1")
	t.Setenv("SMTP_PORT", strconv.Itoa(smtpPort))
	t.Setenv("SMTP_USER", "")
	t.Setenv("SMTP_PASSWORD", "")
	t.Setenv("SMTP_FROM", "newsletter@test.local")

	// --- Penerima webhook share sosial lokal ---
	var whMu sync.Mutex
	var whBodies [][]byte
	var whSigs []string
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		whMu.Lock()
		whBodies = append(whBodies, body)
		whSigs = append(whSigs, r.Header.Get("X-JuGoBlog-Signature"))
		whMu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer receiver.Close()
	const socialSecret = "rahasia-uji-share"
	t.Setenv("SOCIAL_WEBHOOK_URL", receiver.URL)
	t.Setenv("SOCIAL_WEBHOOK_SECRET", socialSecret)

	// --- Seed admin, kategori, artikel, situs kedua, member ---
	adminID := exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role,is_active)
		VALUES ('grwadmin','grwadmin@test.local','x','Admin GRW','grwadmin','admin',1)`)
	adminSID := strings.Repeat("g", 64)
	exec(`DELETE FROM sessions WHERE id=?`, adminSID)
	store := models.NewStore(db)
	if err := store.CreateSession(ctx, adminSID, adminID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	_ = store.SetSettings(ctx, map[string]string{"installed_at": "2026-12-23"})
	if err := store.SaveCategory(ctx, models.Category{Name: "Kategori GRW", Slug: "grw-kategori"}); err != nil {
		t.Fatal(err)
	}
	var catID int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM categories WHERE slug='grw-kategori'`).Scan(&catID); err != nil {
		t.Fatal(err)
	}
	mkPost := func(slug, title, content string) int64 {
		id, err := store.SavePost(ctx, models.Post{
			AuthorID: adminID, CategoryID: catID, Type: "post", Language: "id",
			Title: title, Slug: slug, Excerpt: "ringkasan " + slug,
			ContentHTML: content, Status: "published",
			PublishedAt: time.Now().In(models.Jakarta),
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	premiumID := mkPost("grw-premium", "Artikel Premium GRW",
		"<p>Paragraf bebas GRW.</p><p>RAHASIA-DUA-GRW</p><p>RAHASIA-TIGA-GRW</p>")
	mkPost("grw-utama", "Artikel Utama GRW", "<p>isi utama grw</p>")
	siteBPostID := mkPost("grw-situsb", "Artikel Situs B GRW", "<p>isi situs b grw</p>")
	if err := store.SetPaywall(ctx, premiumID, 1, true); err != nil {
		t.Fatal(err)
	}
	siteBID, err := store.SaveSite(ctx, models.Site{
		Host: "grw-b.test", Name: "Situs B GRW", Title: "Situs B GRW",
		Theme: "berita", Active: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AssignPostSite(ctx, siteBPostID, siteBID, true); err != nil {
		t.Fatal(err)
	}
	if err := store.SavePlan(ctx, models.Plan{
		Slug: "grw-plan", Name: "Paket GRW", Price: 1000, Days: 30, Active: true,
	}); err != nil {
		t.Fatal(err)
	}
	mkMember := func(email string, paid bool) string {
		id, err := store.CreateMember(ctx, email, "Member GRW", "x")
		if err != nil {
			t.Fatal(err)
		}
		if paid {
			orderID, err := store.CreateOrder(ctx, models.MemberOrder{
				MemberID: id, PlanSlug: "grw-plan", Amount: 1000,
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := store.MarkOrderPaid(ctx, orderID); err != nil {
				t.Fatal(err)
			}
		}
		token := "token-" + email
		if err := store.CreateMemberSession(ctx, controllers.TokenHash(token), id, time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		return token
	}
	activeToken := mkMember("grw-aktif@test.local", true)
	inactiveToken := mkMember("grw-nonaktif@test.local", false)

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
	get := func(path, host string, cookies ...*http.Cookie) (int, string) {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		if host != "" {
			req.Host = host
		}
		for _, c := range cookies {
			req.AddCookie(c)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw)
	}
	memberCookie := func(token string) *http.Cookie {
		return &http.Cookie{Name: "jugoblog_member", Value: token}
	}

	// --- #46 paywall: member aktif DULUAN (uji kebocoran cache) ---
	code, body := get("/grw-premium/", "", memberCookie(activeToken))
	if code != 200 || !strings.Contains(body, "RAHASIA-DUA-GRW") || !strings.Contains(body, "RAHASIA-TIGA-GRW") {
		t.Fatalf("member aktif GET premium = %d, isi penuh tidak tampil", code)
	}
	for i := 0; i < 2; i++ { // tamu, lalu tamu lagi dari cache
		code, body = get("/grw-premium/", "")
		if code != 200 || !strings.Contains(body, "Paragraf bebas GRW") ||
			!strings.Contains(body, "Konten premium") ||
			strings.Contains(body, "RAHASIA-DUA-GRW") || strings.Contains(body, "RAHASIA-TIGA-GRW") {
			t.Fatalf("tamu GET premium ke-%d = %d, paywall bocor atau paragraf bebas hilang", i+1, code)
		}
	}
	code, body = get("/grw-premium/", "", memberCookie(inactiveToken))
	if code != 200 || strings.Contains(body, "RAHASIA-DUA-GRW") {
		t.Fatalf("member nonaktif GET premium = %d, paywall bocor", code)
	}
	// Member aktif setelah cache tamu terisi: tetap isi penuh.
	code, body = get("/grw-premium/", "", memberCookie(activeToken))
	if code != 200 || !strings.Contains(body, "RAHASIA-TIGA-GRW") {
		t.Fatalf("member aktif sesudah cache tamu = %d, isi penuh tidak tampil", code)
	}
	code, body = get("/grw-premium/", "", &http.Cookie{Name: "jugoblog_session", Value: adminSID})
	if code != 200 || !strings.Contains(body, "RAHASIA-TIGA-GRW") {
		t.Fatalf("admin GET premium = %d, isi penuh tidak tampil", code)
	}

	// --- #45 multi-site: homepage utama DULUAN (uji kunci cache host) ---
	code, body = get("/", "")
	if code != 200 || !strings.Contains(body, "Artikel Utama GRW") || !strings.Contains(body, "Artikel Situs B GRW") {
		t.Fatalf("homepage utama = %d, artikel utama/situs B tidak tampil", code)
	}
	for i := 0; i < 2; i++ {
		code, body = get("/", "grw-b.test")
		if code != 200 || !strings.Contains(body, "Artikel Situs B GRW") ||
			strings.Contains(body, "Artikel Utama GRW") || strings.Contains(body, "Artikel Premium GRW") {
			t.Fatalf("homepage situs B ke-%d = %d, isolasi bocor", i+1, code)
		}
	}
	if code, _ = get("/grw-utama/", "grw-b.test"); code != http.StatusNotFound {
		t.Fatalf("artikel utama di situs B = %d, mau 404", code)
	}
	code, body = get("/grw-situsb/", "grw-b.test")
	if code != 200 || strings.Contains(body, "Artikel Utama GRW") || strings.Contains(body, "Artikel Premium GRW") {
		t.Fatalf("artikel situs B = %d, sidebar/terkait bocor artikel situs utama", code)
	}
	if code, _ = get("/grw-utama/", ""); code != 200 {
		t.Fatalf("artikel utama di situs utama = %d, mau 200", code)
	}
	if code, body = get("/kategori/grw-kategori/", "grw-b.test"); code != 200 ||
		strings.Contains(body, "Artikel Utama GRW") {
		t.Fatalf("arsip kategori situs B = %d, isolasi bocor", code)
	}

	// --- #42 newsletter: double opt-in -> campaign + share -> unsubscribe ---
	form := url.Values{
		"email": {"grw-sub@test.local"}, "name": {"Pelanggan GRW"}, "csrf": {"token-csrf-grw"},
	}
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/newsletter/subscribe", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-csrf-grw"})
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	loc := resp.Header.Get("Location")
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || !strings.Contains(loc, "flash=") {
		t.Fatalf("subscribe = %d Location %q, mau redirect flash cek email", resp.StatusCode, loc)
	}
	subStatus := func() string {
		var st string
		if err := db.QueryRowContext(ctx,
			`SELECT status FROM newsletter_subscribers WHERE email='grw-sub@test.local'`).Scan(&st); err != nil {
			t.Fatal(err)
		}
		return st
	}
	if st := subStatus(); st != "pending" {
		t.Fatalf("status sesudah subscribe = %q, mau pending (double opt-in)", st)
	}
	mailMu.Lock()
	if len(mails) != 1 {
		mailMu.Unlock()
		t.Fatalf("email konfirmasi terkirim %d, mau 1", len(mails))
	}
	confirmMail := mails[0]
	mailMu.Unlock()
	confirmTok := regexp.MustCompile(`/newsletter/konfirmasi\?token=([0-9a-f]+)`).FindStringSubmatch(confirmMail)
	unsubTok := regexp.MustCompile(`/newsletter/unsubscribe\?token=([0-9a-f]+)`).FindStringSubmatch(confirmMail)
	if confirmTok == nil || unsubTok == nil {
		t.Fatalf("email konfirmasi tidak memuat tautan konfirmasi+unsubscribe: %.300s", confirmMail)
	}
	// Campaign jatuh tempo sebelum konfirmasi: pelanggan pending
	// tidak boleh menerima apa pun.
	if _, err := store.CreateCampaign(ctx, models.Campaign{
		Subject: "GRW Campaign Pending", Body: "isi pending grw",
		ScheduledAt: time.Now().In(models.Jakarta).Add(-time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	_ = app.ProcessDueJobs(ctx)
	mailMu.Lock()
	mailCount := len(mails)
	mailMu.Unlock()
	if mailCount != 1 {
		t.Fatalf("campaign ke pelanggan pending terkirim (%d email), mau tetap 1", mailCount)
	}
	// Klik tautan konfirmasi; klik ulang harus ditolak.
	if code, body = get("/newsletter/konfirmasi?token="+confirmTok[1], ""); code != 200 ||
		!strings.Contains(body, "terkonfirmasi") {
		t.Fatalf("konfirmasi = %d: %.200s", code, body)
	}
	if st := subStatus(); st != "confirmed" {
		t.Fatalf("status sesudah konfirmasi = %q, mau confirmed", st)
	}
	if code, _ = get("/newsletter/konfirmasi?token="+confirmTok[1], ""); code != http.StatusBadRequest {
		t.Fatalf("konfirmasi ulang = %d, mau 400", code)
	}
	// Campaign + share terjadwal jatuh tempo.
	campaignID, err := store.CreateCampaign(ctx, models.Campaign{
		Subject: "GRW Campaign Terjadwal", Body: "Ringkasan artikel GRW",
		ScheduledAt: time.Now().In(models.Jakarta).Add(-time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	shareID, err := store.CreateSocialShare(ctx, models.SocialShare{
		Platform: "facebook", Text: "GRW share terjadwal", URL: "https://example.test/grw",
		ScheduledAt: time.Now().In(models.Jakarta).Add(-time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	if summary := app.ProcessDueJobs(ctx); summary != "Campaign terkirim: 1, share terkirim: 1" {
		t.Fatalf("ProcessDueJobs = %q, mau campaign 1 share 1", summary)
	}
	var campStatus string
	var recipients int
	if err := db.QueryRowContext(ctx,
		`SELECT status,recipients FROM newsletter_campaigns WHERE id=?`, campaignID).
		Scan(&campStatus, &recipients); err != nil {
		t.Fatal(err)
	}
	if campStatus != "sent" || recipients != 1 {
		t.Fatalf("campaign status=%q recipients=%d, mau sent/1", campStatus, recipients)
	}
	var shareStatus string
	if err := db.QueryRowContext(ctx,
		`SELECT status FROM social_shares WHERE id=?`, shareID).Scan(&shareStatus); err != nil {
		t.Fatal(err)
	}
	if shareStatus != "sent" {
		t.Fatalf("share status=%q, mau sent", shareStatus)
	}
	mailMu.Lock()
	if len(mails) != 2 {
		mailMu.Unlock()
		t.Fatalf("email sesudah campaign = %d, mau 2", len(mails))
	}
	campaignMail := mails[1]
	mailMu.Unlock()
	if !strings.Contains(campaignMail, "GRW Campaign Terjadwal") ||
		!strings.Contains(campaignMail, "Ringkasan artikel GRW") {
		t.Fatalf("email campaign tidak utuh: %.300s", campaignMail)
	}
	campaignUnsub := regexp.MustCompile(`/newsletter/unsubscribe\?token=([0-9a-f]+)`).FindStringSubmatch(campaignMail)
	if campaignUnsub == nil {
		t.Fatalf("email campaign tidak memuat tautan unsubscribe: %.300s", campaignMail)
	}
	whMu.Lock()
	if len(whBodies) != 1 {
		whMu.Unlock()
		t.Fatalf("webhook share menerima %d request, mau 1", len(whBodies))
	}
	whBody, whSig := whBodies[0], whSigs[0]
	whMu.Unlock()
	mac := hmac.New(sha256.New, []byte(socialSecret))
	mac.Write(whBody)
	if want := "sha256=" + hex.EncodeToString(mac.Sum(nil)); whSig != want {
		t.Fatalf("tanda tangan share %q, mau %q", whSig, want)
	}
	if !strings.Contains(string(whBody), `"social.share"`) ||
		!strings.Contains(string(whBody), "GRW share terjadwal") {
		t.Fatalf("payload share tidak utuh: %s", whBody)
	}
	// Unsubscribe sekali klik dari tautan campaign, lalu campaign
	// berikutnya tidak lagi terkirim ke pelanggan itu.
	if code, body = get("/newsletter/unsubscribe?token="+campaignUnsub[1], ""); code != 200 ||
		!strings.Contains(body, "berhenti berlangganan") {
		t.Fatalf("unsubscribe = %d: %.200s", code, body)
	}
	if st := subStatus(); st != "unsubscribed" {
		t.Fatalf("status sesudah unsubscribe = %q, mau unsubscribed", st)
	}
	if _, err := store.CreateCampaign(ctx, models.Campaign{
		Subject: "GRW Campaign Sesudah Unsub", Body: "tidak boleh terkirim",
		ScheduledAt: time.Now().In(models.Jakarta).Add(-time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	_ = app.ProcessDueJobs(ctx)
	mailMu.Lock()
	mailCount = len(mails)
	mailMu.Unlock()
	if mailCount != 2 {
		t.Fatalf("campaign sesudah unsubscribe terkirim (%d email), mau tetap 2", mailCount)
	}
}

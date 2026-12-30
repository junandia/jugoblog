package controllers

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/database"
	"github.com/junandia/jugoblog/internal/linkmonitor"
	"github.com/junandia/jugoblog/internal/models"
)

// Integrasi monitor broken link x afiliasi (kartu #68 + #62):
// pemindaian runLinkScan memeriksa URL tujuan afiliasi dengan
// checker yang sama (mock lokal: tujuan "mati" -> broken 404,
// "sehat" -> ok) dan menyimpan status cek per tautan; anchor
// /go/{slug}/ di artikel dilaporkan bermasalah selama fitur
// OFF dan kembali resolved setelah fitur ON + tautan aktif.
// Gate JUGOBLOG_TEST_AFFILIATE=1 + DB_NAME mengandung "test".
// Seed af68scan-.
func TestAffiliateLinkScanIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_AFFILIATE") != "1" {
		t.Skip("JUGOBLOG_TEST_AFFILIATE != 1")
	}
	cfg := config.Load()
	if !strings.Contains(cfg.DBName, "test") {
		t.Fatalf("DB_NAME %q tidak mengandung 'test', menolak jalan", cfg.DBName)
	}
	cfg.SiteURL = "https://blog.test"
	ctx := context.Background()
	db, err := database.Open(ctx, cfg)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	if _, err := database.Migrate(ctx, db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	exec := func(q string, args ...any) int64 {
		res, err := db.ExecContext(ctx, q, args...)
		if err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	exec(`DELETE FROM affiliate_links WHERE slug LIKE 'af68scan-%'`)
	exec(`DELETE FROM posts WHERE slug LIKE 'af68scan-%'`)
	exec(`DELETE FROM settings WHERE setting_key LIKE 'affiliate_%'`)
	defer exec(`DELETE FROM settings WHERE setting_key LIKE 'affiliate_%'`)

	exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role)
		VALUES ('af68scanadmin','af68scanadmin@test.local','x','AF68 Scan','af68scan-admin','admin')
		ON DUPLICATE KEY UPDATE role='admin'`)
	var adminID int64
	if err := db.QueryRowContext(ctx,
		`SELECT id FROM users WHERE username='af68scanadmin'`).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	postID := exec(`INSERT INTO posts (author_id,type,language,title,slug,excerpt,content,status,published_at)
		VALUES (?,'post','id','AF68 Scan Artikel','af68scan-artikel','',
		'<p><a href="/go/af68scan-mati/">tautan mati</a></p>','published','2026-12-10 10:00:00')`, adminID)
	exec(`INSERT INTO affiliate_links (slug,target_url,label,is_active) VALUES
		('af68scan-mati','https://toko.contoh/mati','Mati',1),
		('af68scan-sehat','https://toko.contoh/sehat','Sehat',1)`)

	store := models.NewStore(db)
	app := NewApp(nil, store, cfg)
	// Mock lokal pemeriksa eksternal: tanpa jaringan keluar.
	app.linkCheckerOverride = func(_ context.Context, rawURL string) (linkmonitor.Result, int, string) {
		if strings.Contains(rawURL, "/mati") {
			return linkmonitor.ResultBroken, 404, "HTTP 404"
		}
		return linkmonitor.ResultOK, 200, ""
	}

	checkOf := func(slug string) (result string, status int) {
		_ = db.QueryRowContext(ctx,
			`SELECT check_result, check_status FROM affiliate_links WHERE slug=?`,
			slug).Scan(&result, &status)
		return result, status
	}
	finding := func() (status, detail string, found bool) {
		err := db.QueryRowContext(ctx,
			`SELECT status, detail FROM broken_links WHERE post_id=? AND url='/go/af68scan-mati/'`,
			postID).Scan(&status, &detail)
		return status, detail, err == nil
	}

	// Pindai saat fitur OFF: tujuan mati terdeteksi + anchor
	// afiliasi dilaporkan tidak tampil publik.
	sum, err := app.runLinkScan(ctx)
	if err != nil {
		t.Fatalf("runLinkScan OFF: %v", err)
	}
	if sum.AffiliateChecked < 2 || sum.AffiliateBroken < 1 {
		t.Errorf("ringkasan afiliasi checked=%d broken=%d", sum.AffiliateChecked, sum.AffiliateBroken)
	}
	if res, status := checkOf("af68scan-mati"); res != "broken" || status != 404 {
		t.Errorf("cek tujuan mati=%q/%d mau broken/404", res, status)
	}
	if res, status := checkOf("af68scan-sehat"); res != "ok" || status != 200 {
		t.Errorf("cek tujuan sehat=%q/%d mau ok/200", res, status)
	}
	if status, detail, found := finding(); !found || status != "open" ||
		!strings.Contains(detail, "fitur afiliasi mati") {
		t.Errorf("temuan /go/ saat OFF status=%q detail=%q found=%v", status, detail, found)
	}

	// Fitur ON: anchor afiliasi aktif sehat, temuan resolved;
	// status tujuan mati tetap broken di daftar afiliasi.
	if err := store.SetSettings(ctx, map[string]string{affiliateSettingEnabled: "1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := app.runLinkScan(ctx); err != nil {
		t.Fatalf("runLinkScan ON: %v", err)
	}
	if status, _, found := finding(); !found || status != "resolved" {
		t.Errorf("temuan /go/ saat ON status=%q found=%v mau resolved", status, found)
	}
	if res, _ := checkOf("af68scan-mati"); res != "broken" {
		t.Errorf("cek tujuan mati saat ON=%q mau broken", res)
	}
}

// JuGoBlog — CMS bikinan Junandia dari Golang.
// Entry point: config, database+migration, view, controller, route.
//
// Tanpa config database / belum ada admin, aplikasi masuk mode installer
// web di /install/ (seperti wp-install). Env tetap menang atas file
// config hasil installer (data/config.env).
//
// Flag bootstrap (dijalankan sekali di staging, bukan mode server):
//
//	-version        cetak versi lalu keluar (dipakai entrypoint Docker)
//	-migrate        jalankan migration lalu keluar
//	-seed           seed admin (env ADMIN_USERNAME/ADMIN_PASSWORD),
//	                token API (env API_TOKEN), kategori Umum, artikel pertama
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/controllers"
	"github.com/junandia/jugoblog/internal/database"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/routes"
	"github.com/junandia/jugoblog/internal/upgrade"
	"github.com/junandia/jugoblog/internal/version"
	"github.com/junandia/jugoblog/internal/views"
)

func main() {
	// Subcommand MCP stdio untuk agent AI: `jugoblog mcp`.
	// Mode proxy: JUGOBLOG_URL + JUGOBLOG_TOKEN -> POST /mcp situs.
	// Mode langsung: config database (env/file installer) + token.
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		if err := runMCPStdio(); err != nil {
			fmt.Fprintln(os.Stderr, "jugoblog mcp:", err)
			os.Exit(1)
		}
		return
	}
	migrateOnly := flag.Bool("migrate", false, "jalankan migration lalu keluar")
	seed := flag.Bool("seed", false, "seed admin/token/kategori Umum/artikel pertama lalu keluar")
	showVersion := flag.Bool("version", false, "cetak versi lalu keluar")
	flag.Parse()
	if *showVersion {
		fmt.Println(version.Current())
		return
	}

	cfg := config.Load()
	ctx := context.Background()

	// Upgrade satu klik: penanda pending berarti binary ini baru saja
	// dipasang menggantikan versi lama dan belum terbukti sehat.
	// Kegagalan start/migration/health sebelum penanda bersih memicu
	// rollback otomatis ke binary lama (lihat checkPendingUpgrade).
	pending, pendingActive := checkPendingUpgrade(cfg, *migrateOnly || *seed)
	failStartup := func(format string, args ...any) {
		msg := fmt.Sprintf(format, args...)
		if pendingActive {
			rollbackPending(cfg, pending, msg) // exec binary lama; hanya kembali bila gagal
		}
		log.Fatal(msg)
	}

	var store *models.Store
	installed := false
	if cfg.DBConfigured() {
		db, err := database.Open(ctx, cfg)
		if err != nil {
			if pendingActive {
				failStartup("database setelah upgrade: %v", err)
			}
			// Env staging/production yang databasenya mati adalah error
			// operator: berhenti keras seperti perilaku lama, jangan
			// membuka installer ke publik. Di luar itu (install baru /
			// config file), masuk mode installer agar bisa diperbaiki
			// lewat wizard.
			if cfg.DBFromEnv && cfg.Env != "development" && !*migrateOnly && !*seed {
				log.Fatalf("database: %v", err)
			}
			if *migrateOnly || *seed {
				log.Fatalf("database: %v", err)
			}
			log.Printf("database belum terjangkau (%v): mode installer /install/", err)
			store = models.NewStore(nil)
		} else {
			defer db.Close()
			applied, err := database.Migrate(ctx, db)
			if err != nil {
				failStartup("migration: %v", err)
			}
			if len(applied) > 0 {
				log.Printf("migration diterapkan: %v", applied)
			}
			store = models.NewStore(db)
			log.Printf("database tersambung: %s@%s:%s/%s", cfg.DBUser, cfg.DBHost, cfg.DBPort, cfg.DBName)
			// Terinstall = sudah ada admin. Config env staging yang
			// datanya sudah ada otomatis terinstall, tidak masuk wizard.
			hasAdmin, err := store.HasAdmin(ctx)
			if err != nil {
				failStartup("cek status instalasi: %v", err)
			}
			installed = hasAdmin
			if installed {
				// Judul/deskripsi situs dari settings bila env/file
				// tidak mengaturnya secara eksplisit.
				if v, _ := store.GetSetting(ctx, "site_title"); v != "" && os.Getenv("SITE_TITLE") == "" {
					cfg.SiteTitle = v
				}
				if v, _ := store.GetSetting(ctx, "site_description"); v != "" && os.Getenv("SITE_DESCRIPTION") == "" {
					cfg.SiteDescription = v
				}
			}
		}
	} else {
		if pendingActive {
			failStartup("config database hilang setelah upgrade")
		}
		store = models.NewStore(nil)
		log.Print("belum terinstall: mode installer web di /install/")
	}

	// Audit hasil upgrade yang dicatat proses/entrypoint sebelumnya
	// (mis. rollback karena binary baru tidak bisa start sama sekali).
	if store.DB != nil {
		auditUpgradeResult(ctx, cfg, store)
	}

	if *migrateOnly {
		log.Print("migration selesai")
		return
	}
	if *seed {
		if err := runSeed(ctx, store); err != nil {
			log.Fatalf("seed: %v", err)
		}
		log.Print("seed selesai")
		return
	}

	v, err := views.New()
	if err != nil {
		failStartup("gagal memuat template: %v", err)
	}
	app := controllers.NewApp(v, store, cfg)
	app.SetInstalled(installed)
	// Monitoring internal: muat base metrik per jam, flush berkala,
	// dan ping database untuk alert (kartu #39).
	app.StartMonitoring(ctx)
	app.StartFeatureJobs(ctx)
	if !installed {
		log.Print("JuGoBlog belum terinstall — buka /install/ untuk wizard instalasi")
	}
	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           routes.New(app),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      120 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	// Shutdown anggun saat SIGTERM/SIGINT (Docker stop / systemd):
	// request berjalan diselesaikan, bukan dipotong.
	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
		<-sig
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	log.Printf("JuGoBlog %s jalan di http://localhost:%s (env=%s noindex=%v installed=%v lock=%v)", version.Current(), cfg.Port, cfg.Env, cfg.NoIndex, installed, cfg.HasInstalledLock())
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()
	if pendingActive {
		// Binary baru wajib lolos self health check /healthz dalam
		// batas waktu; lolos = penanda dibersihkan + audit sukses,
		// gagal = rollback ke binary lama.
		if err := selfHealthCheck(cfg.Port, errCh); err != nil {
			rollbackPending(cfg, pending, "health check setelah upgrade gagal: "+err.Error())
			log.Fatalf("health check setelah upgrade gagal dan rollback tidak bisa exec: %v", err)
		}
		_ = upgrade.RemovePending(cfg.DataDir)
		now := time.Now().In(models.Jakarta).Format(time.RFC3339)
		_ = store.SetSettings(ctx, map[string]string{
			"update_status": "terbaru", "update_latest_version": pending.ToVersion,
			"last_upgrade_at": now, "last_upgrade_by": pending.Username,
		})
		details := "upgrade " + pending.FromVersion + " -> " + pending.ToVersion +
			" sehat; backup DB " + filepath.Base(pending.DBBackup) +
			"; backup binary " + filepath.Base(pending.BackupBinary)
		if err := store.InsertAudit(ctx, models.AuditEntry{
			Username: pending.Username, Action: "system.upgrade_success",
			ObjectType: "system", ObjectLabel: "upgrade " + pending.FromVersion + " -> " + pending.ToVersion,
			Details: details,
		}); err != nil {
			log.Printf("audit upgrade sukses gagal dicatat: %v", err)
		}
		log.Printf("upgrade %s -> %s terbukti sehat, penanda pending dibersihkan", pending.FromVersion, pending.ToVersion)
	}
	if err := <-errCh; err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

// checkPendingUpgrade membaca penanda upgrade pending saat startup.
// Mengembalikan penanda + true bila binary ini adalah binary baru yang
// masih harus membuktikan diri sehat. Rollback langsung (exec binary
// lama) terjadi bila binary baru sudah dua kali start tanpa pernah
// sehat — anti loop crash-restart di service manager.
func checkPendingUpgrade(cfg config.Config, bootstrap bool) (upgrade.Pending, bool) {
	if bootstrap {
		return upgrade.Pending{}, false
	}
	pending, ok, err := upgrade.ReadPending(cfg.DataDir)
	if err != nil {
		log.Printf("penanda upgrade tidak terbaca (%v); lanjut start normal, periksa folder data", err)
		return upgrade.Pending{}, false
	}
	if !ok {
		// Bersihkan sisa .old Windows dari upgrade sebelumnya.
		if exe, err := upgrade.ExecutablePath(); err == nil {
			_ = os.Remove(exe + ".old")
		}
		return upgrade.Pending{}, false
	}
	if version.Current() != pending.ToVersion {
		// Yang berjalan bukan binary target: rollback sudah terjadi
		// (entrypoint Docker/image), atau operator memasang binary
		// lain. Catat sebagai rollback, jangan klaim sukses.
		reason := "versi berjalan " + version.Current() + " bukan target upgrade " +
			pending.ToVersion + " (rollback/entrypoint/operator sudah memulihkan binary lain)"
		log.Printf("upgrade pending dibatalkan: %s", reason)
		_ = upgrade.RemovePending(cfg.DataDir)
		_ = upgrade.WriteResult(cfg.DataDir, upgrade.Result{
			Action: "system.upgrade_rollback", FromVersion: pending.FromVersion,
			ToVersion: pending.ToVersion, Username: pending.Username,
			Reason: reason, At: time.Now().UTC(),
		})
		return upgrade.Pending{}, false
	}
	if pending.Attempts >= 2 {
		rollbackPending(cfg, pending, "binary baru sudah start berulang tanpa pernah sehat")
		log.Fatal("rollback upgrade gagal exec binary lama")
	}
	pending.Attempts++
	if err := upgrade.WritePending(cfg.DataDir, pending); err != nil {
		log.Printf("gagal memperbarui penanda upgrade: %v", err)
	}
	log.Printf("start binary hasil upgrade %s -> %s (percobaan %d); menunggu health check",
		pending.FromVersion, pending.ToVersion, pending.Attempts)
	return pending, true
}

// rollbackPending memulihkan binary lama dari backup, menghapus
// penanda, menulis file hasil untuk diaudit proses berikutnya, lalu
// exec binary lama. Hanya kembali bila ada langkah yang gagal.
func rollbackPending(cfg config.Config, pending upgrade.Pending, reason string) {
	log.Printf("ROLLBACK upgrade %s -> %s: %s", pending.FromVersion, pending.ToVersion, reason)
	exe, err := upgrade.ExecutablePath()
	if err != nil {
		log.Printf("rollback gagal: lokasi binary tidak diketahui: %v", err)
		return
	}
	if err := upgrade.RestoreBinary(exe, pending.BackupBinary); err != nil {
		log.Printf("rollback gagal memulihkan binary lama dari %s: %v", pending.BackupBinary, err)
		return
	}
	_ = upgrade.RemovePending(cfg.DataDir)
	_ = upgrade.WriteResult(cfg.DataDir, upgrade.Result{
		Action: "system.upgrade_rollback", FromVersion: pending.FromVersion,
		ToVersion: pending.ToVersion, Username: pending.Username,
		Reason: reason, At: time.Now().UTC(),
	})
	log.Printf("binary lama %s dipulihkan; exec ulang", pending.FromVersion)
	if err := upgrade.Restart(exe); err != nil {
		log.Printf("rollback: exec binary lama gagal: %v", err)
	}
}

// auditUpgradeResult menulis audit dari file hasil upgrade (rollback
// oleh entrypoint/proses sebelumnya) lalu menghapus filenya.
func auditUpgradeResult(ctx context.Context, cfg config.Config, store *models.Store) {
	res, ok, err := upgrade.ReadResult(cfg.DataDir)
	if err != nil || !ok {
		return
	}
	action := res.Action
	if action != "system.upgrade_rollback" && action != "system.upgrade_failed" {
		action = "system.upgrade_failed"
	}
	details := "upgrade " + res.FromVersion + " -> " + res.ToVersion + ": " + res.Reason
	if len(details) > 1000 {
		details = details[:1000]
	}
	if err := store.InsertAudit(ctx, models.AuditEntry{
		Username: res.Username, Action: action, ObjectType: "system",
		ObjectLabel: "upgrade " + res.FromVersion + " -> " + res.ToVersion,
		Details:     details,
	}); err != nil {
		log.Printf("audit hasil upgrade gagal dicatat: %v", err)
		return // file dibiarkan agar dicoba lagi start berikutnya
	}
	_ = upgrade.RemoveResult(cfg.DataDir)
	log.Printf("hasil upgrade dicatat ke audit: %s", details)
}

// selfHealthCheck menunggu /healthz menjawab OK dalam batas waktu
// (default 60 detik, override UPGRADE_HEALTH_TIMEOUT_SECONDS).
func selfHealthCheck(port string, errCh <-chan error) error {
	timeout := 60 * time.Second
	if v := os.Getenv("UPGRADE_HEALTH_TIMEOUT_SECONDS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			timeout = time.Duration(n) * time.Second
		}
	}
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: 2 * time.Second}
	for {
		select {
		case err := <-errCh:
			return fmt.Errorf("server berhenti sebelum sehat: %v", err)
		default:
		}
		resp, err := client.Get("http://127.0.0.1:" + port + "/healthz")
		if err == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK && strings.Contains(string(body), "OK") {
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("/healthz tidak OK dalam %s", timeout)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// runSeed bootstrap generik: admin (env ADMIN_USERNAME/ADMIN_PASSWORD/
// ADMIN_EMAIL), token API (env API_TOKEN), kategori Umum, artikel pertama.
// Author/kategori/halaman situs tertentu datang dari importer, bukan seed.
func runSeed(ctx context.Context, store *models.Store) error {
	if store.DB == nil {
		return models.ErrNoDB
	}
	adminUser := os.Getenv("ADMIN_USERNAME")
	if adminUser == "" {
		adminUser = "admin"
	}
	adminEmail := os.Getenv("ADMIN_EMAIL")
	if adminEmail == "" {
		adminEmail = "admin@example.com"
	}
	admin := models.User{Username: adminUser, Email: adminEmail,
		DisplayName: "Admin", Slug: "admin", Role: "admin"}
	if pw := os.Getenv("ADMIN_PASSWORD"); pw != "" {
		hash, err := controllers.HashPassword(pw)
		if err != nil {
			return err
		}
		admin.PasswordHash = hash
	}
	adminID, err := store.UpsertUser(ctx, admin)
	if err != nil {
		return err
	}
	log.Printf("user siap: %s (%s)", admin.DisplayName, admin.Role)
	if token := os.Getenv("API_TOKEN"); token != "" {
		if err := store.UpsertAPITokenForUser(ctx, "publikasi-otomatis", controllers.TokenHash(token), controllers.NormalizeScopes(controllers.MCPScopeOptions), adminID); err != nil {
			return err
		}
		log.Print("token API siap (hash tersimpan)")
	}
	if err := store.EnsureSeed(ctx); err != nil {
		return err
	}
	cats, err := store.Categories(ctx)
	if err != nil {
		return err
	}
	var catID int64
	for _, c := range cats {
		if c.Slug == "umum" {
			catID = c.ID
		}
	}
	siteTitle, _ := store.GetSetting(ctx, "site_title")
	if siteTitle == "" {
		siteTitle = "JuGoBlog"
	}
	if err := store.SeedWelcomePosts(ctx, adminID, catID, siteTitle); err != nil {
		return err
	}
	log.Print("artikel pertama dwibahasa siap: /halo-dari-jugoblog/ + /en/hello-from-jugoblog/")
	return nil
}

// runMCPStdio menjalankan server MCP transport stdio (JSON-RPC per
// baris). Stdout khusus protokol; semua log ke stderr.
func runMCPStdio() error {
	token := os.Getenv("JUGOBLOG_TOKEN")
	if token == "" {
		token = os.Getenv("API_TOKEN")
	}
	if token == "" {
		return fmt.Errorf("set JUGOBLOG_TOKEN (token API dari admin API/MCP)")
	}
	if siteURL := strings.TrimRight(os.Getenv("JUGOBLOG_URL"), "/"); siteURL != "" {
		return proxyMCPStdio(siteURL, token)
	}
	cfg := config.Load()
	if !cfg.DBConfigured() {
		return fmt.Errorf("database belum terkonfigurasi: set JUGOBLOG_URL untuk mode proxy, atau config database untuk mode langsung")
	}
	ctx := context.Background()
	db, err := database.Open(ctx, cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	if _, err := database.Migrate(ctx, db); err != nil {
		return err
	}
	v, err := views.New()
	if err != nil {
		return err
	}
	app := controllers.NewApp(v, models.NewStore(db), cfg)
	app.SetInstalled(true)
	return app.ServeMCPStdio(ctx, token, os.Stdin, os.Stdout)
}

// proxyMCPStdio meneruskan pesan stdio ke endpoint Streamable HTTP
// /mcp situs JuGoBlog (agent lokal tanpa akses database).
func proxyMCPStdio(siteURL, token string) error {
	endpoint := siteURL
	if !strings.HasSuffix(endpoint, "/mcp") {
		endpoint += "/mcp"
	}
	client := &http.Client{Timeout: 60 * time.Second}
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64<<10), 8<<20)
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader([]byte(line)))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("MCP-Protocol-Version", "2025-06-18")
		resp, err := client.Do(req)
		if err != nil {
			writeMCPProxyError(out, line, "gagal menghubungi "+endpoint+": "+err.Error())
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if resp.StatusCode == http.StatusAccepted {
			continue // notifikasi
		}
		if resp.StatusCode != http.StatusOK {
			writeMCPProxyError(out, line, fmt.Sprintf("HTTP %d dari %s: %s",
				resp.StatusCode, endpoint, strings.TrimSpace(string(body))))
			continue
		}
		_, _ = out.Write(bytes.TrimSpace(body))
		_ = out.WriteByte('\n')
		if err := out.Flush(); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func writeMCPProxyError(out *bufio.Writer, line, msg string) {
	var req struct {
		ID json.RawMessage `json:"id"`
	}
	_ = json.Unmarshal([]byte(line), &req)
	if len(req.ID) == 0 {
		return
	}
	resp, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": req.ID,
		"error": map[string]any{"code": -32000, "message": msg},
	})
	_, _ = out.Write(append(resp, '\n'))
	_ = out.Flush()
}

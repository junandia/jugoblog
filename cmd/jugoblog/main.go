// JuGoBlog — CMS blog Golang untuk junandia.my.id.
// Entry point: config, database+migration, view, controller, route.
//
// Tanpa config database / belum ada admin, aplikasi masuk mode installer
// web di /install/ (seperti wp-install). Env tetap menang atas file
// config hasil installer (data/config.env).
//
// Flag bootstrap (dijalankan sekali di staging, bukan mode server):
//
//	-migrate        jalankan migration lalu keluar
//	-seed           seed admin (env ADMIN_USERNAME/ADMIN_PASSWORD),
//	                4 author blog, token API (env API_TOKEN), artikel contoh
package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/controllers"
	"github.com/junandia/jugoblog/internal/database"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/routes"
	"github.com/junandia/jugoblog/internal/version"
	"github.com/junandia/jugoblog/internal/views"
)

func main() {
	migrateOnly := flag.Bool("migrate", false, "jalankan migration lalu keluar")
	seed := flag.Bool("seed", false, "seed admin/author/token/artikel contoh lalu keluar")
	flag.Parse()

	cfg := config.Load()
	ctx := context.Background()

	var store *models.Store
	installed := false
	if cfg.DBConfigured() {
		db, err := database.Open(ctx, cfg)
		if err != nil {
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
				log.Fatalf("migration: %v", err)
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
				log.Fatalf("cek status instalasi: %v", err)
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
		store = models.NewStore(nil)
		log.Print("belum terinstall: mode installer web di /install/")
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
		log.Fatalf("gagal memuat template: %v", err)
	}
	app := controllers.NewApp(v, store, cfg)
	app.SetInstalled(installed)
	if !installed {
		log.Print("JuGoBlog belum terinstall — buka /install/ untuk wizard instalasi")
	}
	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           routes.New(app),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("JuGoBlog %s jalan di http://localhost:%s (env=%s noindex=%v installed=%v lock=%v)", version.Current(), cfg.Port, cfg.Env, cfg.NoIndex, installed, cfg.HasInstalledLock())
	log.Fatal(srv.ListenAndServe())
}

// runSeed membuat admin + 4 author + token API + artikel contoh staging.
// Password admin dan token mentah hanya dibaca dari environment server,
// yang tersimpan di database hanya hash-nya.
func runSeed(ctx context.Context, store *models.Store) error {
	if store.DB == nil {
		return models.ErrNoDB
	}
	adminUser := os.Getenv("ADMIN_USERNAME")
	if adminUser == "" {
		adminUser = "admin"
	}
	authors := []models.User{
		{Username: adminUser, Email: "admin@junandia.my.id", DisplayName: "Admin Junandia", Slug: "admin", Role: "admin"},
		{Username: "nenden-penulis", Email: "n-widiyawati@junandia.my.id", DisplayName: "N Widiyawati", Slug: "nenden-penulis", Role: "author"},
		{Username: "nenden", Email: "r-junandia@junandia.my.id", DisplayName: "R Junandia", Slug: "nenden", Role: "author"},
		{Username: "ukkasya", Email: "uz-junandia@junandia.my.id", DisplayName: "U Z Junandia", Slug: "ukkasya", Role: "author"},
		{Username: "profesor", Email: "profesor@junandia.my.id", DisplayName: "Profesor", Slug: "profesor", Role: "author"},
	}
	var adminID int64
	for i, u := range authors {
		if i == 0 {
			if pw := os.Getenv("ADMIN_PASSWORD"); pw != "" {
				hash, err := controllers.HashPassword(pw)
				if err != nil {
					return err
				}
				u.PasswordHash = hash
			}
		} else {
			// Author belum bisa login sampai password-nya diatur admin;
			// hash acak dari token server membuat akun terkunci aman.
			hash, err := controllers.HashPassword("terkunci-" + u.Username + "-" + os.Getenv("API_TOKEN"))
			if err != nil {
				return err
			}
			u.PasswordHash = hash
		}
		id, err := store.UpsertUser(ctx, u)
		if err != nil {
			return err
		}
		if i == 0 {
			adminID = id
		}
		log.Printf("user siap: %s (%s)", u.DisplayName, u.Role)
	}
	if token := os.Getenv("API_TOKEN"); token != "" {
		if err := store.UpsertAPIToken(ctx, "publikasi-otomatis", controllers.TokenHash(token)); err != nil {
			return err
		}
		log.Print("token API siap (hash tersimpan)")
	}
	// Artikel contoh staging agar halaman publik terbukti dari database.
	cats, err := store.Categories(ctx)
	if err != nil {
		return err
	}
	var catID int64
	for _, c := range cats {
		if c.Slug == "pemrograman" {
			catID = c.ID
		}
	}
	examples := []models.Post{
		{
			AuthorID: adminID, CategoryID: catID, Type: "post",
			Title: "[Seed Staging] Halo dari Database JuGoBlog", Slug: "seed-staging-halo-dari-database",
			Excerpt:     "Artikel contoh staging untuk membuktikan halaman publik tampil dari database.",
			ContentHTML: "<p>Ini artikel contoh <strong>seed staging</strong> JuGoBlog. Isinya tersimpan di MariaDB staging dan tampil lewat repository Go.</p><p>Artikel ini akan tergantikan data impor WordPress.</p>",
			Status:      "published", PublishedAt: time.Now().In(models.Jakarta),
			MetaTitle: "Seed Staging JuGoBlog", MetaDescription: "Artikel contoh staging JuGoBlog dari database.",
			FocusKeyword: "jugoblog staging",
		},
		{
			AuthorID: adminID, CategoryID: catID, Type: "page",
			Title: "Tentang Kami", Slug: "tentang",
			Excerpt:     "Halaman contoh staging.",
			ContentHTML: "<p>Halaman statis contoh dari database staging JuGoBlog.</p>",
			Status:      "published", PublishedAt: time.Now().In(models.Jakarta),
		},
	}
	for _, p := range examples {
		if existing, err := store.PostBySlug(ctx, p.Slug); err == nil {
			p.ID = existing.ID
		}
		if _, err := store.SavePost(ctx, p); err != nil {
			return err
		}
		log.Printf("artikel contoh siap: /%s/", p.Slug)
	}
	return nil
}

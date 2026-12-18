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
//	                token API (env API_TOKEN), kategori Umum, artikel pertama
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
	seed := flag.Bool("seed", false, "seed admin/token/kategori Umum/artikel pertama lalu keluar")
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
		if err := store.UpsertAPIToken(ctx, "publikasi-otomatis", controllers.TokenHash(token)); err != nil {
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
	welcome := models.Post{
		AuthorID: adminID, CategoryID: catID, Type: "post",
		Title: "Halo dari JuGoBlog", Slug: "halo-dari-jugoblog",
		Excerpt:     "Artikel pertama situs ini, dibuat otomatis oleh JuGoBlog.",
		ContentHTML: "<p>Selamat datang. Situs ini berjalan di JuGoBlog, CMS bikinan Junandia dari Golang. Masuk ke <a href=\"/admin/\">panel admin</a> untuk menulis artikel pertama Anda, lalu hapus atau ubah artikel contoh ini.</p>",
		Status:      "published", PublishedAt: time.Now().In(models.Jakarta),
	}
	if existing, err := store.PostBySlug(ctx, welcome.Slug); err == nil {
		welcome.ID = existing.ID
	}
	if _, err := store.SavePost(ctx, welcome); err != nil {
		return err
	}
	log.Printf("artikel pertama siap: /%s/", welcome.Slug)
	return nil
}

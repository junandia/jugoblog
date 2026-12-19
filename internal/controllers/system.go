package controllers

// Halaman admin Sistem: versi + cek update GitHub, refresh instalasi,
// dan reinstall bersih. Hanya admin yang login (RequireAuth di routes;
// handler juga memeriksa role admin secara eksplisit).

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/junandia/jugoblog/internal/database"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/updatecheck"
	"github.com/junandia/jugoblog/internal/upgrade"
	"github.com/junandia/jugoblog/internal/version"
)

// updateCacheTTL: hasil cek update disimpan di settings selama ini;
// tombol "Cek Update" selalu memaksa cek baru.
const updateCacheTTL = 6 * time.Hour

type systemData struct {
	Page
	Version        string
	Repo           string
	HasGitHubToken bool
	UpdateStatus   string // "", "terbaru", "ada-baru", "tidak-diketahui"
	LatestVersion  string
	ReleaseName    string
	ReleaseURL     string
	ReleaseNotes   string
	CheckedAt      string
	LastRefresh    string
	LastReinstall  string
	// Upgrade satu klik: platform didukung + nama asset rilisnya.
	UpgradeSupported bool
	UpgradeAsset     string
	Platform         string
	LastUpgrade      string
	// Pengaturan Terjemahan (auto-translate, translate.go).
	Translate translateSettingsView
	// Backup object storage + restore 1 klik (#35).
	Backup backupView
}

// requireAdmin memastikan user login berperan admin.
func (a *App) requireAdmin(w http.ResponseWriter, r *http.Request) (models.User, bool) {
	user, ok := a.currentUser(r)
	if !ok {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return user, false
	}
	if user.Role != "admin" {
		http.Error(w, "halaman Sistem hanya untuk admin", http.StatusForbidden)
		return user, false
	}
	return user, true
}

func (a *App) systemPageData(r *http.Request) systemData {
	ctx := r.Context()
	get := func(k string) string { v, _ := a.Store.GetSetting(ctx, k); return v }
	asset, supported := upgrade.CurrentAssetName()
	_, translateView := a.effectiveTranslateConfig(ctx)
	return systemData{
		Translate:        translateView,
		Backup:           a.backupStatus(ctx),
		UpgradeSupported: supported,
		UpgradeAsset:     asset,
		Platform:         runtime.GOOS + "/" + runtime.GOARCH,
		LastUpgrade:      get("last_upgrade_at"),
		Version:          version.Current(),
		Repo:             a.Cfg.GitHubRepo,
		HasGitHubToken:   a.Cfg.GitHubToken != "",
		UpdateStatus:     get("update_status"),
		LatestVersion:    get("update_latest_version"),
		ReleaseName:      get("update_release_name"),
		ReleaseURL:       get("update_release_url"),
		ReleaseNotes:     get("update_release_notes"),
		CheckedAt:        get("update_checked_at"),
		LastRefresh:      get("last_refresh_at"),
		LastReinstall:    get("last_reinstall_at"),
	}
}

func (a *App) renderSystem(w http.ResponseWriter, r *http.Request, flash, errMsg string, status int) {
	p := a.page(w, r, "Sistem — JuGoBlog")
	p.Active = "system"
	p.Flash = flash
	p.Error = errMsg
	data := a.systemPageData(r)
	data.Page = p
	a.render(w, "admin_system", data, status)
}

// System menampilkan halaman Sistem/Update/Reinstall.
func (a *App) System(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	// Cache basi (>6 jam) dicek ulang diam-diam; kegagalan jaringan
	// tidak boleh merusak halaman, jadi errornya hanya dicatat status.
	if a.updateCacheStale(r.Context()) {
		_ = a.checkUpdate(r.Context())
	}
	a.renderSystem(w, r, r.URL.Query().Get("flash"), "", http.StatusOK)
}

func (a *App) updateCacheStale(ctx context.Context) bool {
	v, _ := a.Store.GetSetting(ctx, "update_checked_at")
	if v == "" {
		return true
	}
	t, err := time.Parse(time.RFC3339, v)
	return err != nil || time.Since(t) > updateCacheTTL
}

// checkUpdate memanggil GitHub Releases API dan menyimpan hasilnya
// (termasuk kegagalan yang jujur) ke settings sebagai cache.
func (a *App) checkUpdate(ctx context.Context) error {
	checker := updatecheck.Checker{
		BaseURL: a.Cfg.GitHubAPIURL,
		Repo:    a.Cfg.GitHubRepo,
		Token:   a.Cfg.GitHubToken,
	}
	now := time.Now().In(models.Jakarta).Format(time.RFC3339)
	rel, err := checker.Latest(ctx)
	if err != nil {
		status := "tidak-diketahui"
		_ = a.Store.SetSettings(ctx, map[string]string{
			"update_status": status, "update_checked_at": now,
		})
		return err
	}
	status := "terbaru"
	if updatecheck.IsNewer(version.Current(), rel.Version) {
		status = "ada-baru"
	}
	return a.Store.SetSettings(ctx, map[string]string{
		"update_status":         status,
		"update_latest_version": rel.Version,
		"update_release_name":   rel.Name,
		"update_release_url":    rel.URL,
		"update_release_notes":  rel.Notes,
		"update_checked_at":     now,
	})
}

// CheckUpdate menangani tombol Cek Update (selalu paksa cek baru).
func (a *App) CheckUpdate(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	if err := a.checkUpdate(r.Context()); err != nil {
		a.audit(r, user, "", "system.check_update", "system", 0, "cek update", "gagal: "+err.Error())
		msg := "Cek update gagal: tidak bisa menghubungi GitHub. Coba lagi nanti."
		if errors.Is(err, updatecheck.ErrNoRelease) {
			msg = "Belum bisa memastikan versi terbaru: belum ada release yang diterbitkan di GitHub, atau GitHub sedang tidak terjangkau/rate-limit."
		}
		a.renderSystem(w, r, "", msg, http.StatusOK)
		return
	}
	data := a.systemPageData(r)
	a.audit(r, user, "", "system.check_update", "system", 0, "cek update",
		"status: "+data.UpdateStatus+", terpasang "+version.Current()+", terbaru "+data.LatestVersion)
	flash := "JuGoBlog Anda sudah versi terbaru (" + version.Current() + ")."
	if data.UpdateStatus == "ada-baru" {
		flash = "Ada versi baru JuGoBlog: " + data.LatestVersion + " (terpasang " + version.Current() + "). Lihat catatan rilis di bawah."
	}
	a.renderSystem(w, r, flash, "", http.StatusOK)
}

// RefreshInstall menjalankan ulang migration + seed idempotent.
// Artikel dan user tidak disentuh.
func (a *App) RefreshInstall(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	applied, err := database.Migrate(ctx, a.Store.DB)
	if err != nil {
		a.renderSystem(w, r, "", "Refresh gagal saat migration. Periksa log server.", http.StatusInternalServerError)
		log.Printf("refresh instalasi oleh %s gagal migration: %v", user.Username, err)
		return
	}
	if err := a.Store.EnsureSeed(ctx); err != nil {
		a.renderSystem(w, r, "", "Refresh gagal saat seed dasar. Periksa log server.", http.StatusInternalServerError)
		log.Printf("refresh instalasi oleh %s gagal seed: %v", user.Username, err)
		return
	}
	now := time.Now().In(models.Jakarta).Format(time.RFC3339)
	_ = a.Store.SetSettings(ctx, map[string]string{
		"last_refresh_at": now, "last_refresh_by": user.Username,
	})
	a.InvalidateRedirects() // settings/seed bisa berubah: cache publik dibuang
	log.Printf("refresh instalasi oleh %s: migration baru %v, seed dasar dipastikan", user.Username, applied)
	a.audit(r, user, "", "system.refresh", "system", 0, "refresh instalasi",
		"migration baru: "+strings.Join(applied, ","))
	msg := "Instalasi diperbarui: migration dan data dasar dipastikan lengkap. Artikel dan user tidak berubah."
	if len(applied) > 0 {
		msg += " Migration baru diterapkan: " + strings.Join(applied, ", ") + "."
	}
	a.renderSystem(w, r, msg, "", http.StatusOK)
}

// ReinstallClean adalah reinstall bersih: backup otomatis wajib,
// konfirmasi ketik REINSTALL + password admin, lalu database
// dikosongkan, config/lock dihapus, sesi diakhiri, wizard dibuka lagi.
func (a *App) ReinstallClean(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	if r.FormValue("confirm") != "REINSTALL" {
		a.renderSystem(w, r, "", "Reinstall dibatalkan: ketik REINSTALL persis untuk konfirmasi.", http.StatusUnprocessableEntity)
		return
	}
	// User sesi tidak membawa password_hash; ambil ulang dari database.
	full, err := a.Store.UserByUsername(r.Context(), user.Username)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(full.PasswordHash), []byte(r.FormValue("password"))) != nil {
		a.limiter.recordFail(r, user.Username)
		a.renderSystem(w, r, "", "Reinstall dibatalkan: password admin salah.", http.StatusUnauthorized)
		return
	}
	ctx := r.Context()
	backupName, err := a.backupBeforeReinstall(ctx)
	if err != nil {
		log.Printf("reinstall oleh %s dibatalkan, backup gagal: %v", user.Username, err)
		a.renderSystem(w, r, "", "Reinstall dibatalkan karena backup otomatis gagal. Data tidak diubah.", http.StatusInternalServerError)
		return
	}
	// Audit dicatat di log server karena tabel audit_logs ikut
	// ter-drop bersama database; baris audit di bawah hanya bertahan
	// bila pengosongan gagal. Nama backup ikut dicatat di log server
	// supaya bisa ditemukan lagi setelah reinstall.
	a.audit(r, user, "", "system.reinstall", "system", 0, "reinstall bersih", "backup: "+backupName)
	log.Printf("reinstall bersih oleh %s pada %s, backup: %s",
		user.Username, time.Now().In(models.Jakarta).Format(time.RFC3339), backupName)
	if err := a.Store.DropAllTables(ctx); err != nil {
		log.Printf("reinstall oleh %s gagal mengosongkan tabel: %v", user.Username, err)
		a.renderSystem(w, r, "", "Backup berhasil ("+backupName+") tetapi pengosongan database gagal. Periksa log server.", http.StatusInternalServerError)
		return
	}
	// Hapus config installer + penanda; env server (bila ada) tetap
	// menang saat restart, wizard menulis config baru.
	_ = os.Remove(a.Cfg.ConfigFile)
	_ = a.Cfg.RemoveInstalledLock()
	// Akhiri sesi: tabel sessions sudah terhapus, cookie dibersihkan,
	// status aplikasi kembali belum terinstall.
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r),
	})
	a.mu.Lock()
	a.installed.Store(false)
	// Prefill wizard dengan koneksi yang sama, password dikosongkan.
	a.Cfg.DBPass = ""
	a.Cfg.InstalledMarker = false
	a.mu.Unlock()
	log.Printf("reinstall bersih selesai oleh %s; installer dibuka kembali, backup %s", user.Username, backupName)
	http.Redirect(w, r, "/install/", http.StatusSeeOther)
}

// backupBeforeReinstall menulis dump SQL ke DataDir/backups dengan
// izin 600 dan mengembalikan nama filenya.
func (a *App) backupBeforeReinstall(ctx context.Context) (string, error) {
	_, name, err := a.backupDatabase(ctx, "backup-sebelum-reinstall-")
	return name, err
}

// backupDatabase menulis dump SQL murni Go ke DataDir/backups/<prefix>
// <timestamp>.sql (izin 600, folder 700) dan mengembalikan path +
// keterangan "nama (N byte)". Dipakai reinstall dan upgrade satu klik;
// kegagalan apa pun membatalkan aksi pemanggilnya.
func (a *App) backupDatabase(ctx context.Context, prefix string) (string, string, error) {
	dir := filepath.Join(a.Cfg.DataDir, "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", "", err
	}
	name := prefix + time.Now().In(models.Jakarta).Format("20060102-150405") + ".sql"
	path := filepath.Join(dir, name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		// Nama bentrok (detik sama): tambah akhiran acak.
		name = strings.TrimSuffix(name, ".sql") + "-" + randomHex(3) + ".sql"
		path = filepath.Join(dir, name)
		f, err = os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return "", "", err
		}
	}
	if err := a.Store.DumpDatabase(ctx, f); err != nil {
		f.Close()
		os.Remove(path)
		return "", "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		return "", "", err
	}
	info, err := os.Stat(path)
	if err != nil || info.Size() == 0 {
		os.Remove(path)
		return "", "", fmt.Errorf("file backup kosong")
	}
	return path, name + " (" + strconv.FormatInt(info.Size(), 10) + " byte)", nil
}

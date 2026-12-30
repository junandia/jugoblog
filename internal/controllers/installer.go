package controllers

// Installer web JuGoBlog seperti wp-install WordPress.
//
// Aktif hanya sebelum terinstall (belum ada user admin). Wizard 5 langkah:
// 1 selamat datang + cek kebutuhan, 2 koneksi database, 3 informasi situs,
// 4 akun admin, 5 ringkasan + install. State wizard disimpan server-side
// (cookie acak, memori, kedaluwarsa 1 jam) supaya password database/admin
// tidak pernah bolak-balik di hidden field HTML. Begitu install selesai,
// /install/ terkunci permanen: GET redirect ke home, POST ditolak 403.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/mail"
	"net/url"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/database"
	"github.com/junandia/jugoblog/internal/models"
)

const installCookie = "jugoblog_install"

type wizardState struct {
	expires   time.Time
	DBHost    string
	DBPort    string
	DBName    string
	DBUser    string
	DBPass    string
	CreateDB  bool
	DBTested  bool
	SiteTitle string
	SiteDesc  string
	SiteURL   string
	Timezone  string
	Language  string
	Username  string
	Email     string
	Display   string
	Password  string
}

type requirement struct {
	Name   string
	Detail string
	OK     bool
}

type installData struct {
	Page
	Step         int
	Requirements []requirement
	Form         wizardState
	Success      bool
	APIToken     string
	AdminUser    string
}

var (
	dbNameRe   = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)
	dbUserRe   = regexp.MustCompile(`^[A-Za-z0-9_.\-]{1,64}$`)
	dbHostRe   = regexp.MustCompile(`^[A-Za-z0-9._\-]{1,255}$`)
	usernameRe = regexp.MustCompile(`^[a-z0-9_.\-]{3,32}$`)
)

// wizard mengambil/membuat state wizard dari cookie.
func (a *App) wizard(w http.ResponseWriter, r *http.Request) *wizardState {
	a.wizardMu.Lock()
	defer a.wizardMu.Unlock()
	now := time.Now()
	for id, st := range a.wizardSessions {
		if now.After(st.expires) {
			delete(a.wizardSessions, id)
		}
	}
	if c, err := r.Cookie(installCookie); err == nil {
		if st, ok := a.wizardSessions[c.Value]; ok {
			st.expires = now.Add(time.Hour)
			return st
		}
	}
	if len(a.wizardSessions) >= 1024 {
		// Pengaman memori: sesi wizard tanpa cookie tidak menumpuk.
		for id := range a.wizardSessions {
			delete(a.wizardSessions, id)
			break
		}
	}
	id := randomHex(24)
	st := &wizardState{
		expires: now.Add(time.Hour),
		DBHost:  a.Cfg.DBHost, DBPort: a.Cfg.DBPort, DBName: a.Cfg.DBName,
		DBUser: a.Cfg.DBUser, CreateDB: true,
		SiteTitle: a.Cfg.SiteTitle, SiteDesc: a.Cfg.SiteDescription,
		SiteURL: a.Cfg.SiteURL, Timezone: "Asia/Jakarta", Language: "id",
	}
	if st.DBHost == "" {
		st.DBHost = "127.0.0.1"
	}
	if st.DBPort == "" {
		st.DBPort = "3306"
	}
	if st.DBName == "" {
		st.DBName = "jugoblog"
	}
	a.wizardSessions[id] = st
	http.SetCookie(w, &http.Cookie{
		Name: installCookie, Value: id, Path: "/install",
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r),
		MaxAge: 3600,
	})
	return st
}

func (a *App) requirements() []requirement {
	drivers := sql.Drivers()
	hasMySQL := false
	for _, d := range drivers {
		if d == "mysql" {
			hasMySQL = true
		}
	}
	_, tzErr := time.LoadLocation("Asia/Jakarta")
	return []requirement{
		{"Binary JuGoBlog", "Go " + runtime.Version(), true},
		{"Driver MySQL/MariaDB", "terdaftar di binary", hasMySQL},
		{"Folder config bisa ditulis", filepath.Dir(a.Cfg.ConfigFile), config.WritableDir(filepath.Dir(a.Cfg.ConfigFile))},
		{"Folder uploads bisa ditulis", a.Cfg.UploadDir, config.WritableDir(a.Cfg.UploadDir)},
		{"Zona waktu Asia/Jakarta", "data tzdata tersedia", tzErr == nil},
	}
}

func (a *App) renderInstall(w http.ResponseWriter, r *http.Request, step int, st *wizardState, errMsg, flash string, status int) {
	p := a.page(w, r, "Install JuGoBlog")
	p.Error = errMsg
	p.Flash = flash
	data := installData{Page: p, Step: step, Form: *st}
	// Password tidak pernah ditampilkan ulang ke HTML.
	data.Form.DBPass = ""
	data.Form.Password = ""
	if step == 1 {
		data.Requirements = a.requirements()
	}
	a.render(w, "install", data, status)
}

// InstallForm menampilkan wizard (GET /install/).
// logInstallAttempt mencatat percobaan akses installer setelah
// terinstall (method, path, IP) untuk audit keamanan.
func (a *App) logInstallAttempt(r *http.Request) {
	ip := r.Header.Get("CF-Connecting-IP")
	if ip == "" {
		ip = r.RemoteAddr
	}
	log.Printf("installer terkunci: percobaan %s %s dari %s ditolak", r.Method, r.URL.Path, ip)
}

// InstallStatus menjawab status instalasi (satu-satunya subpath
// installer yang tetap boleh diakses setelah terinstall).
func (a *App) InstallStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"installed": a.Installed()})
}

// InstallLocked menolak semua method/subpath installer lain.
// Setelah terinstall: 403 + log. Sebelum terinstall: arahkan ke wizard.
func (a *App) InstallLocked(w http.ResponseWriter, r *http.Request) {
	if a.Installed() {
		a.logInstallAttempt(r)
		http.Error(w, "JuGoBlog sudah terinstall. Installer terkunci.", http.StatusForbidden)
		return
	}
	http.Redirect(w, r, "/install/", http.StatusSeeOther)
}

func (a *App) InstallForm(w http.ResponseWriter, r *http.Request) {
	if a.Installed() {
		a.logInstallAttempt(r)
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	st := a.wizard(w, r)
	step, _ := strconv.Atoi(r.URL.Query().Get("step"))
	if step < 1 || step > 5 {
		step = 1
	}
	a.renderInstall(w, r, step, st, "", "", http.StatusOK)
}

// InstallPost memproses tiap langkah wizard (POST /install/).
func (a *App) InstallPost(w http.ResponseWriter, r *http.Request) {
	if a.Installed() {
		a.logInstallAttempt(r)
		http.Error(w, "JuGoBlog sudah terinstall. Installer terkunci.", http.StatusForbidden)
		return
	}
	if !validCSRF(r) {
		http.Error(w, "token CSRF tidak valid, muat ulang halaman", http.StatusForbidden)
		return
	}
	st := a.wizard(w, r)
	action := r.FormValue("action")
	switch action {
	case "step1":
		for _, req := range a.requirements() {
			if !req.OK {
				a.renderInstall(w, r, 1, st, "Kebutuhan belum terpenuhi: "+req.Name+". Perbaiki dulu lalu muat ulang.", "", http.StatusUnprocessableEntity)
				return
			}
		}
		http.Redirect(w, r, "/install/?step=2", http.StatusSeeOther)
	case "testdb", "step2":
		a.installStepDB(w, r, st, action == "testdb")
	case "step3":
		a.installStepSite(w, r, st)
	case "step4":
		a.installStepAdmin(w, r, st)
	case "install":
		a.installRun(w, r, st)
	default:
		http.Redirect(w, r, "/install/", http.StatusSeeOther)
	}
}

func validateDBForm(st *wizardState) string {
	switch {
	case !dbHostRe.MatchString(st.DBHost):
		return "Host database tidak valid."
	case !validPort(st.DBPort):
		return "Port database harus angka 1–65535."
	case !dbNameRe.MatchString(st.DBName):
		return "Nama database hanya boleh huruf, angka, dan underscore (maks 64)."
	case !dbUserRe.MatchString(st.DBUser):
		return "User database tidak valid."
	}
	return ""
}

func validPort(s string) bool {
	n, err := strconv.Atoi(s)
	return err == nil && n >= 1 && n <= 65535
}

func (a *App) installStepDB(w http.ResponseWriter, r *http.Request, st *wizardState, testOnly bool) {
	st.DBHost = strings.TrimSpace(r.FormValue("db_host"))
	st.DBPort = strings.TrimSpace(r.FormValue("db_port"))
	st.DBName = strings.TrimSpace(r.FormValue("db_name"))
	st.DBUser = strings.TrimSpace(r.FormValue("db_user"))
	if pw := r.FormValue("db_password"); pw != "" {
		st.DBPass = pw
	}
	st.CreateDB = r.FormValue("create_db") == "1"
	st.DBTested = false
	if msg := validateDBForm(st); msg != "" {
		a.renderInstall(w, r, 2, st, msg, "", http.StatusUnprocessableEntity)
		return
	}
	if a.installLimiter.blocked(r, "install") {
		a.renderInstall(w, r, 2, st, "Terlalu banyak percobaan gagal. Coba lagi 15 menit lagi.", "", http.StatusTooManyRequests)
		return
	}
	if err := testDBConnection(r.Context(), st); err != nil {
		a.installLimiter.recordFail(r, "install")
		a.renderInstall(w, r, 2, st, friendlyDBError(err), "", http.StatusUnprocessableEntity)
		return
	}
	st.DBTested = true
	if testOnly {
		a.renderInstall(w, r, 2, st, "", "Koneksi database berhasil.", http.StatusOK)
		return
	}
	http.Redirect(w, r, "/install/?step=3", http.StatusSeeOther)
}

// testDBConnection membuktikan koneksi server + database tujuan.
// Bila CreateDB, database dibuat bila belum ada (nama sudah divalidasi
// whitelist, jadi aman di-quote sebagai identifier).
func testDBConnection(ctx context.Context, st *wizardState) error {
	cfg := config.Config{DBHost: st.DBHost, DBPort: st.DBPort, DBName: st.DBName, DBUser: st.DBUser, DBPass: st.DBPass}
	raw, err := database.OpenRaw(ctx, cfg)
	if err != nil {
		return err
	}
	defer raw.Close()
	if st.CreateDB {
		if _, err := raw.ExecContext(ctx,
			"CREATE DATABASE IF NOT EXISTS `"+st.DBName+"` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
			return err
		}
	}
	db, err := database.Open(ctx, cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	// Tolak database yang sudah berisi instalasi JuGoBlog lain.
	var tables int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM information_schema.TABLES
		WHERE TABLE_SCHEMA=? AND TABLE_NAME='users'`, st.DBName).Scan(&tables); err == nil && tables > 0 {
		var admins int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE role='admin'").Scan(&admins); err == nil && admins > 0 {
			return errors.New("database sudah berisi instalasi JuGoBlog (admin sudah ada); installer menolak menimpa data")
		}
	}
	return nil
}

// friendlyDBError menerjemahkan error driver jadi pesan ramah tanpa
// membocorkan password/DSN.
func friendlyDBError(err error) string {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "Access denied"):
		return "Koneksi ditolak: user atau password database salah, atau user tidak punya hak ke database itu."
	case strings.Contains(msg, "Unknown database"):
		return "Database belum ada. Centang \"Buat database bila belum ada\" atau buat dulu di server."
	case strings.Contains(msg, "connection refused"), strings.Contains(msg, "i/o timeout"),
		strings.Contains(msg, "no such host"), strings.Contains(msg, "dial tcp"):
		return "Tidak bisa menjangkau server database. Periksa host dan port, dan pastikan MariaDB/MySQL berjalan."
	case strings.Contains(msg, "sudah berisi instalasi"):
		return "Database itu sudah berisi instalasi JuGoBlog. Installer menolak menimpa data yang ada."
	default:
		return "Koneksi database gagal. Periksa kembali isian database lalu coba lagi."
	}
}

func validateSiteForm(st *wizardState) string {
	if strings.TrimSpace(st.SiteTitle) == "" || len(st.SiteTitle) > 120 {
		return "Judul situs wajib diisi (maks 120 karakter)."
	}
	if len(st.SiteDesc) > 300 {
		return "Deskripsi situs maks 300 karakter."
	}
	u, err := url.Parse(st.SiteURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "URL situs harus diawali http:// atau https:// dan berisi domain."
	}
	if _, err := time.LoadLocation(st.Timezone); err != nil {
		return "Zona waktu tidak dikenal."
	}
	if st.Language != "id" && st.Language != "en" {
		return "Bahasa harus id atau en."
	}
	return ""
}

func (a *App) installStepSite(w http.ResponseWriter, r *http.Request, st *wizardState) {
	st.SiteTitle = strings.TrimSpace(r.FormValue("site_title"))
	st.SiteDesc = strings.TrimSpace(r.FormValue("site_description"))
	st.SiteURL = strings.TrimRight(strings.TrimSpace(r.FormValue("site_url")), "/")
	st.Timezone = strings.TrimSpace(r.FormValue("timezone"))
	st.Language = strings.TrimSpace(r.FormValue("language"))
	if msg := validateSiteForm(st); msg != "" {
		a.renderInstall(w, r, 3, st, msg, "", http.StatusUnprocessableEntity)
		return
	}
	http.Redirect(w, r, "/install/?step=4", http.StatusSeeOther)
}

// passwordStrength skor 0-4 untuk indikator + validasi minimum.
func passwordStrength(pw string) int {
	score := 0
	if len(pw) >= 10 {
		score++
	}
	if len(pw) >= 14 {
		score++
	}
	var lower, upper, digit, symbol bool
	for _, c := range pw {
		switch {
		case unicode.IsLower(c):
			lower = true
		case unicode.IsUpper(c):
			upper = true
		case unicode.IsDigit(c):
			digit = true
		default:
			symbol = true
		}
	}
	kinds := 0
	for _, b := range []bool{lower, upper, digit, symbol} {
		if b {
			kinds++
		}
	}
	if kinds >= 3 {
		score++
	}
	if kinds == 4 {
		score++
	}
	if score > 4 {
		score = 4
	}
	return score
}

func validateAdminForm(st *wizardState, confirm string) string {
	switch {
	case !usernameRe.MatchString(st.Username):
		return "Username 3–32 karakter: huruf kecil, angka, titik, strip, underscore."
	case st.Display == "" || len(st.Display) > 100:
		return "Nama tampil wajib diisi (maks 100 karakter)."
	case len(st.Password) < 10:
		return "Password admin minimal 10 karakter."
	case st.Password != confirm:
		return "Konfirmasi password tidak sama."
	}
	if _, err := mail.ParseAddress(st.Email); err != nil {
		return "Alamat email tidak valid."
	}
	return ""
}

func (a *App) installStepAdmin(w http.ResponseWriter, r *http.Request, st *wizardState) {
	st.Username = strings.ToLower(strings.TrimSpace(r.FormValue("username")))
	st.Email = strings.TrimSpace(r.FormValue("email"))
	st.Display = strings.TrimSpace(r.FormValue("display_name"))
	st.Password = r.FormValue("password")
	if msg := validateAdminForm(st, r.FormValue("password_confirm")); msg != "" {
		st.Password = ""
		a.renderInstall(w, r, 4, st, msg, "", http.StatusUnprocessableEntity)
		return
	}
	http.Redirect(w, r, "/install/?step=5", http.StatusSeeOther)
}

// installRun menjalankan instalasi sesungguhnya.
func (a *App) installRun(w http.ResponseWriter, r *http.Request, st *wizardState) {
	if msg := validateDBForm(st); msg != "" {
		a.renderInstall(w, r, 2, st, msg, "", http.StatusUnprocessableEntity)
		return
	}
	if msg := validateSiteForm(st); msg != "" {
		a.renderInstall(w, r, 3, st, msg, "", http.StatusUnprocessableEntity)
		return
	}
	if msg := validateAdminForm(st, st.Password); msg != "" {
		a.renderInstall(w, r, 4, st, msg, "", http.StatusUnprocessableEntity)
		return
	}
	if a.installLimiter.blocked(r, "install") {
		a.renderInstall(w, r, 5, st, "Terlalu banyak percobaan gagal. Coba lagi 15 menit lagi.", "", http.StatusTooManyRequests)
		return
	}
	ctx := r.Context()
	if err := testDBConnection(ctx, st); err != nil {
		a.installLimiter.recordFail(r, "install")
		a.renderInstall(w, r, 2, st, friendlyDBError(err), "", http.StatusUnprocessableEntity)
		return
	}
	newCfg := a.Cfg
	newCfg.DBHost, newCfg.DBPort, newCfg.DBName = st.DBHost, st.DBPort, st.DBName
	newCfg.DBUser, newCfg.DBPass = st.DBUser, st.DBPass
	newCfg.SiteTitle, newCfg.SiteDescription = st.SiteTitle, st.SiteDesc
	newCfg.SiteURL, newCfg.Timezone, newCfg.Language = st.SiteURL, st.Timezone, st.Language

	// Tulis config dulu (600): bila langkah berikutnya gagal, restart
	// tetap masuk installer dengan isian database yang sama.
	vals := map[string]string{
		"INSTALLED": "1", "APP_ENV": newCfg.Env, "APP_PORT": newCfg.Port,
		"SITE_URL": newCfg.SiteURL, "SITE_TITLE": newCfg.SiteTitle,
		"SITE_DESCRIPTION": newCfg.SiteDescription, "TIMEZONE": newCfg.Timezone,
		"LANGUAGE": newCfg.Language, "UPLOAD_DIR": newCfg.UploadDir,
		"DATA_DIR": newCfg.DataDir,
		"DB_HOST":  newCfg.DBHost, "DB_PORT": newCfg.DBPort, "DB_NAME": newCfg.DBName,
		"DB_USER": newCfg.DBUser, "DB_PASSWORD": newCfg.DBPass,
	}
	if newCfg.NoIndex {
		vals["NOINDEX"] = "1"
	}
	if err := config.WriteFile(newCfg.ConfigFile, vals); err != nil {
		a.renderInstall(w, r, 5, st, "Gagal menulis file config. Pastikan folder data bisa ditulis user aplikasi.", "", http.StatusInternalServerError)
		return
	}
	db, err := database.Open(ctx, newCfg)
	if err != nil {
		a.installLimiter.recordFail(r, "install")
		a.renderInstall(w, r, 2, st, friendlyDBError(err), "", http.StatusUnprocessableEntity)
		return
	}
	if _, err := database.Migrate(ctx, db); err != nil {
		db.Close()
		a.renderInstall(w, r, 5, st, "Migration database gagal. Periksa hak user database (CREATE/ALTER/INDEX).", "", http.StatusInternalServerError)
		return
	}
	store := models.NewStore(db)
	has, err := store.HasAdmin(ctx)
	if err != nil {
		db.Close()
		a.serverError(w, "cek instalasi lama", err)
		return
	}
	if has {
		db.Close()
		a.renderInstall(w, r, 5, st, "Database sudah berisi instalasi JuGoBlog. Installer menolak menimpa data.", "", http.StatusConflict)
		return
	}
	hash, err := hashPassword(st.Password)
	if err != nil {
		db.Close()
		a.serverError(w, "hash password admin", err)
		return
	}
	adminID, err := store.UpsertUser(ctx, models.User{
		Username: st.Username, Email: st.Email, PasswordHash: hash,
		DisplayName: st.Display, Slug: models.Slugify(st.Username), Role: "admin",
	})
	if err != nil {
		db.Close()
		a.renderInstall(w, r, 5, st, "Gagal membuat akun admin. Username/email mungkin sudah dipakai.", "", http.StatusUnprocessableEntity)
		return
	}
	token := "jgb_" + randomHex(24)
	if err := store.UpsertAPITokenForUser(ctx, "installer-awal", TokenHash(token), NormalizeScopes(MCPScopeOptions), adminID); err != nil {
		db.Close()
		a.serverError(w, "buat token API", err)
		return
	}
	now := time.Now().In(models.Jakarta)
	if err := store.SetSettings(ctx, map[string]string{
		"site_title": st.SiteTitle, "site_description": st.SiteDesc,
		"site_url": st.SiteURL, "timezone": st.Timezone, "language": st.Language,
		"installed_at": now.Format(time.RFC3339), "installed_via": "web-installer",
	}); err != nil {
		db.Close()
		a.serverError(w, "simpan pengaturan situs", err)
		return
	}
	// Seed generik: hanya kategori Umum (migration 0002) + artikel pertama.
	// Tidak ada kategori/halaman bawaan situs tertentu di fresh install.
	if err := store.EnsureSeed(ctx); err != nil {
		db.Close()
		a.serverError(w, "seed awal", err)
		return
	}
	var umumID int64
	if cats, err := store.Categories(ctx); err == nil {
		for _, c := range cats {
			if c.Slug == "umum" {
				umumID = c.ID
			}
		}
	}
	// Artikel pertama dwibahasa berpasangan seperti "Hello world!"
	// WordPress: Halo dari JuGoBlog + Hello from JuGoBlog.
	if err := store.SeedWelcomePosts(ctx, adminID, umumID, st.SiteTitle); err != nil {
		db.Close()
		a.serverError(w, "artikel pertama", err)
		return
	}
	// Penanda ganda: settings installed_at (di atas) + file lock.
	if err := newCfg.WriteInstalledLock("installed_at=" + now.Format(time.RFC3339) + "\ninstalled_via=web-installer\n"); err != nil {
		db.Close()
		a.serverError(w, "tulis penanda terinstall", err)
		return
	}
	// Tukar state aplikasi tanpa restart, lalu kunci installer.
	store.OnPostChange = a.indexNowPostChange
	a.mu.Lock()
	oldDB := a.Store.DB
	a.Store = store
	a.Cfg = newCfg
	a.installed.Store(true)
	a.mu.Unlock()
	a.InvalidateRedirects()
	if oldDB != nil {
		oldDB.Close()
	}
	a.wizardMu.Lock()
	if c, err := r.Cookie(installCookie); err == nil {
		delete(a.wizardSessions, c.Value)
	}
	a.wizardMu.Unlock()
	st.Password = ""
	st.DBPass = ""
	p := a.page(w, r, "Install Selesai — JuGoBlog")
	a.render(w, "install", installData{
		Page: p, Step: 6, Success: true, APIToken: token, AdminUser: st.Username,
		Form: wizardState{SiteTitle: st.SiteTitle, SiteURL: st.SiteURL},
	}, http.StatusOK)
}

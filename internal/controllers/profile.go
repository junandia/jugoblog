package controllers

// Halaman Profil & Keamanan (/admin/profile): status dan pengelolaan
// 2FA TOTP milik user yang sedang login, plus halaman Audit Log
// (/admin/audit, khusus admin) dan form kode 2FA saat login
// (/admin/login/2fa).
//
// Alur aktivasi: tombol mulai -> secret pending (kedaluwarsa 10
// menit) ditampilkan sebagai QR + teks -> user memasukkan kode
// pertama dari aplikasi authenticator -> barulah 2FA aktif dan kode
// pemulihan ditampilkan SEKALI. Mematikan/regenerasi wajib password
// + kode TOTP/pemulihan.

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"html/template"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/totp"
)

const (
	challengeCookie   = "jugoblog_2fa"
	challengeTTL      = 5 * time.Minute
	challengeMaxTries = 5
	pendingTTL        = 10 * time.Minute
	totpIssuer        = "JuGoBlog"
)

type profileData struct {
	Page
	ProfileUser models.User
	// ProfileForm partial profil author kaya (kartu #64): profil
	// sendiri + pilihan avatar media library.
	ProfileForm   authorProfileFormData
	TOTPEnabled   bool
	TOTPEnabledAt time.Time
	PendingSecret string       // hanya saat penyiapan, untuk QR + entri manual
	PendingQR     template.URL // data URI PNG (template.URL agar tidak di-sanitize)
	RecoveryLeft  int
	RecoveryCodes []string // hanya render sekali setelah dibuat
	RecoveryIsNew bool
}

func (a *App) renderProfile(w http.ResponseWriter, r *http.Request, user models.User, flash, errMsg string, recovery []string, status int) {
	ctx := r.Context()
	// Profil author segar dari DB (sesi bisa basi setelah admin
	// mengubah profil); isian form yang gagal validasi (errMsg
	// terisi dari UpdateOwnProfile) dipertahankan apa adanya.
	if errMsg == "" {
		if fresh, err := a.Store.UserByID(ctx, user.ID); err == nil {
			user = fresh
		}
	}
	state, err := a.Store.TOTPState(ctx, user.ID)
	if err != nil {
		a.serverError(w, "profil keamanan", err)
		return
	}
	page := a.page(w, r, "Profil & Keamanan — JuGoBlog")
	page.Active = "profile"
	page.Flash = flash
	page.Error = errMsg
	data := profileData{
		Page:        page,
		ProfileUser: user,
		ProfileForm: authorProfileFormData{User: user,
			Media: a.avatarMediaOptions(r, user, user)},
		TOTPEnabled:   state.Enabled(),
		TOTPEnabledAt: state.EnabledAt,
		RecoveryCodes: recovery,
		RecoveryIsNew: len(recovery) > 0,
	}
	if state.Enabled() {
		data.RecoveryLeft, _ = a.Store.RecoveryCodesRemaining(ctx, user.ID)
	} else if state.PendingValid(time.Now().In(models.Jakarta)) {
		data.PendingSecret = state.PendingSecret
		otpauth := totp.OTPAuthURL(totpIssuer, user.Username, state.PendingSecret)
		if png, err := totp.QRPNG(otpauth, 256); err == nil {
			data.PendingQR = template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(png))
		} else {
			log.Printf("buat QR 2FA gagal: %v", err)
		}
	}
	a.render(w, "admin_profile", data, status)
}

// Profile menampilkan halaman Profil & Keamanan.
func (a *App) Profile(w http.ResponseWriter, r *http.Request) {
	user, ok := a.currentUser(r)
	if !ok {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	a.renderProfile(w, r, user, r.URL.Query().Get("flash"), "", nil, http.StatusOK)
}

// StartTOTPSetup membuat secret pending baru dan menampilkan QR.
// 2FA belum aktif sampai kode pertama terverifikasi.
func (a *App) StartTOTPSetup(w http.ResponseWriter, r *http.Request) {
	user, ok := a.currentUser(r)
	if !ok {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	state, err := a.Store.TOTPState(r.Context(), user.ID)
	if err != nil {
		a.serverError(w, "mulai 2FA", err)
		return
	}
	if state.Enabled() {
		a.renderProfile(w, r, user, "", "2FA sudah aktif. Matikan dulu bila ingin mengganti aplikasi authenticator.", nil, http.StatusUnprocessableEntity)
		return
	}
	secret, err := totp.GenerateSecret()
	if err != nil {
		a.serverError(w, "buat secret 2FA", err)
		return
	}
	expires := time.Now().In(models.Jakarta).Add(pendingTTL)
	if err := a.Store.SetTOTPPending(r.Context(), user.ID, secret, expires); err != nil {
		a.serverError(w, "simpan secret pending 2FA", err)
		return
	}
	a.renderProfile(w, r, user,
		"Pindai QR dengan aplikasi authenticator, lalu masukkan kode 6 digit untuk mengaktifkan. Secret ini kedaluwarsa dalam 10 menit.",
		"", nil, http.StatusOK)
}

// VerifyTOTPSetup memverifikasi kode pertama; sukses = 2FA aktif +
// kode pemulihan ditampilkan sekali.
func (a *App) VerifyTOTPSetup(w http.ResponseWriter, r *http.Request) {
	user, ok := a.currentUser(r)
	if !ok {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	ctx := r.Context()
	state, err := a.Store.TOTPState(ctx, user.ID)
	if err != nil {
		a.serverError(w, "verifikasi 2FA", err)
		return
	}
	if state.Enabled() {
		a.renderProfile(w, r, user, "", "2FA sudah aktif.", nil, http.StatusUnprocessableEntity)
		return
	}
	if !state.PendingValid(time.Now().In(models.Jakarta)) {
		a.renderProfile(w, r, user, "", "Penyiapan 2FA sudah kedaluwarsa. Klik mulai lagi untuk secret baru.", nil, http.StatusUnprocessableEntity)
		return
	}
	if _, ok := totp.Verify(state.PendingSecret, r.FormValue("code"), time.Now()); !ok {
		a.audit(r, user, "", "user.2fa_setup_failed", "user", user.ID, user.Username, "kode verifikasi pertama salah")
		a.renderProfile(w, r, user, "", "Kode tidak cocok. Pastikan jam HP benar, lalu coba kode berikutnya.", nil, http.StatusUnprocessableEntity)
		return
	}
	codes, hashes, err := newRecoveryCodes()
	if err != nil {
		a.serverError(w, "buat kode pemulihan", err)
		return
	}
	if err := a.Store.EnableTOTP(ctx, user.ID, state.PendingSecret, hashes); err != nil {
		a.serverError(w, "aktifkan 2FA", err)
		return
	}
	a.audit(r, user, "", "user.2fa_enabled", "user", user.ID, user.Username, "2FA TOTP diaktifkan")
	a.renderProfile(w, r, user,
		"2FA aktif. Simpan kode pemulihan di bawah ini sekarang — hanya ditampilkan sekali ini.",
		"", codes, http.StatusOK)
}

// CancelTOTPSetup membatalkan secret pending.
func (a *App) CancelTOTPSetup(w http.ResponseWriter, r *http.Request) {
	user, ok := a.currentUser(r)
	if !ok {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	_ = a.Store.ClearTOTPPending(r.Context(), user.ID)
	http.Redirect(w, r, "/admin/profile?flash=Penyiapan+2FA+dibatalkan", http.StatusSeeOther)
}

// DisableTOTP mematikan 2FA; wajib password + kode TOTP/pemulihan.
func (a *App) DisableTOTP(w http.ResponseWriter, r *http.Request) {
	user, ok := a.currentUser(r)
	if !ok {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	if !a.confirmPasswordAndCode(w, r, user) {
		return
	}
	if err := a.Store.DisableTOTP(r.Context(), user.ID); err != nil {
		a.serverError(w, "matikan 2FA", err)
		return
	}
	a.audit(r, user, "", "user.2fa_disabled", "user", user.ID, user.Username, "2FA dimatikan")
	a.renderProfile(w, r, user, "2FA sudah dimatikan. Login berikutnya hanya memakai password.", "", nil, http.StatusOK)
}

// RegenerateRecoveryCodes mengganti seluruh kode pemulihan; wajib
// password + kode. Kode baru ditampilkan sekali.
func (a *App) RegenerateRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	user, ok := a.currentUser(r)
	if !ok {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	if !a.confirmPasswordAndCode(w, r, user) {
		return
	}
	codes, hashes, err := newRecoveryCodes()
	if err != nil {
		a.serverError(w, "buat kode pemulihan", err)
		return
	}
	if err := a.Store.ReplaceRecoveryCodes(r.Context(), user.ID, hashes); err != nil {
		a.serverError(w, "regenerasi kode pemulihan", err)
		return
	}
	a.audit(r, user, "", "user.recovery_regenerated", "user", user.ID, user.Username, "kode pemulihan dibuat ulang; kode lama tidak berlaku")
	a.renderProfile(w, r, user,
		"Kode pemulihan baru dibuat; kode lama tidak berlaku lagi. Simpan sekarang — hanya ditampilkan sekali ini.",
		"", codes, http.StatusOK)
}

// confirmPasswordAndCode memeriksa password akun + kode faktor kedua
// untuk aksi keamanan sensitif. Merender error profil bila gagal.
func (a *App) confirmPasswordAndCode(w http.ResponseWriter, r *http.Request, user models.User) bool {
	state, err := a.Store.TOTPState(r.Context(), user.ID)
	if err != nil {
		a.serverError(w, "cek status 2FA", err)
		return false
	}
	if !state.Enabled() {
		a.renderProfile(w, r, user, "", "2FA belum aktif.", nil, http.StatusUnprocessableEntity)
		return false
	}
	full, err := a.Store.UserByID(r.Context(), user.ID)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(full.PasswordHash), []byte(r.FormValue("password"))) != nil {
		a.limiter.recordFail(r, user.Username)
		a.audit(r, user, "", "user.security_confirm_failed", "user", user.ID, user.Username, "password konfirmasi salah")
		a.renderProfile(w, r, user, "", "Password salah, aksi dibatalkan.", nil, http.StatusUnauthorized)
		return false
	}
	ok, _, replay := a.verifySecondFactor(r, user, state, r.FormValue("code"))
	if !ok {
		msg := "Kode 2FA/pemulihan salah, aksi dibatalkan."
		if replay {
			msg = "Kode itu sudah pernah dipakai. Tunggu kode berikutnya dari aplikasi authenticator."
		}
		a.audit(r, user, "", "user.security_confirm_failed", "user", user.ID, user.Username, "kode konfirmasi salah")
		a.renderProfile(w, r, user, "", msg, nil, http.StatusUnauthorized)
		return false
	}
	return true
}

// verifySecondFactor memeriksa kode TOTP (dengan anti-replay counter)
// atau kode pemulihan (sekali pakai, langsung ditandai terpakai).
// Mengembalikan ok, metode ("totp"/"recovery"), dan apakah penolakan
// karena replay kode TOTP.
func (a *App) verifySecondFactor(r *http.Request, user models.User, state models.TOTPState, code string) (bool, string, bool) {
	code = strings.TrimSpace(code)
	ctx := r.Context()
	if totp.LooksLikeRecoveryCode(code) {
		used, err := a.Store.ConsumeRecoveryCode(ctx, user.ID, totp.RecoveryCodeHash(code))
		if err != nil {
			log.Printf("cek kode pemulihan gagal: %v", err)
			return false, "", false
		}
		if used {
			return true, "recovery", false
		}
		return false, "", false
	}
	counter, ok := totp.Verify(state.Secret, code, time.Now())
	if !ok {
		return false, "", false
	}
	claimed, err := a.Store.ClaimTOTPCounter(ctx, user.ID, counter)
	if err != nil {
		log.Printf("catat counter TOTP gagal: %v", err)
		return false, "", false
	}
	if !claimed {
		return false, "", true // replay kode yang sama
	}
	return true, "totp", false
}

func newRecoveryCodes() ([]string, []string, error) {
	codes, err := totp.GenerateRecoveryCodes(totp.RecoveryCodeCount)
	if err != nil {
		return nil, nil, err
	}
	hashes := make([]string, len(codes))
	for i, c := range codes {
		hashes[i] = totp.RecoveryCodeHash(c)
	}
	return codes, hashes, nil
}

// --- Login tahap kedua ------------------------------------------------

func challengeHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (a *App) setChallengeCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: challengeCookie, Value: token, Path: "/admin",
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r),
		MaxAge: int(challengeTTL.Seconds()),
	})
}

func (a *App) clearChallengeCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: challengeCookie, Value: "", Path: "/admin", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r),
	})
}

// startLoginChallenge dipanggil setelah password benar untuk user
// ber-2FA: sesi penuh BELUM dibuat, hanya challenge 5 menit.
func (a *App) startLoginChallenge(w http.ResponseWriter, r *http.Request, user models.User) {
	token := randomHex(32)
	expires := time.Now().In(models.Jakarta).Add(challengeTTL)
	if err := a.Store.CreateLoginChallenge(r.Context(), challengeHash(token), user.ID, expires); err != nil {
		a.serverError(w, "buat challenge 2FA", err)
		return
	}
	a.setChallengeCookie(w, r, token)
	a.audit(r, user, "", "login.2fa_required", "user", user.ID, user.Username, "password benar, menunggu kode 2FA")
	http.Redirect(w, r, "/admin/login/2fa", http.StatusSeeOther)
}

type login2FAData struct{ Page }

// Login2FAForm menampilkan form kode 2FA bila challenge masih hidup.
func (a *App) Login2FAForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.currentUser(r); ok {
		http.Redirect(w, r, "/admin/", http.StatusSeeOther)
		return
	}
	if _, _, ok := a.liveChallenge(r); !ok {
		http.Redirect(w, r, "/admin/login?error="+strings.ReplaceAll("Sesi verifikasi kedaluwarsa, login lagi dari awal.", " ", "+"), http.StatusSeeOther)
		return
	}
	a.render(w, "login_2fa", login2FAData{Page: a.page(w, r, "Verifikasi 2FA — JuGoBlog")}, http.StatusOK)
}

// liveChallenge membaca cookie challenge dan memastikan belum
// kedaluwarsa. Mengembalikan hash token + challenge.
func (a *App) liveChallenge(r *http.Request) (string, models.LoginChallenge, bool) {
	c, err := r.Cookie(challengeCookie)
	if err != nil || c.Value == "" {
		return "", models.LoginChallenge{}, false
	}
	hash := challengeHash(c.Value)
	ch, err := a.Store.LoginChallengeByHash(r.Context(), hash)
	if err != nil {
		return "", models.LoginChallenge{}, false
	}
	if time.Now().In(models.Jakarta).After(ch.ExpiresAt) {
		_ = a.Store.DeleteLoginChallenge(r.Context(), hash)
		return "", models.LoginChallenge{}, false
	}
	return hash, ch, true
}

// Login2FA memverifikasi kode TOTP/pemulihan; sukses barulah sesi
// penuh dibuat. Maks 5 kode salah lalu challenge hangus, ditambah
// rate-limit login yang sama dengan tahap password.
func (a *App) Login2FA(w http.ResponseWriter, r *http.Request) {
	hash, ch, ok := a.liveChallenge(r)
	if !ok {
		a.clearChallengeCookie(w, r)
		http.Redirect(w, r, "/admin/login?error=Sesi+verifikasi+kedaluwarsa,+login+lagi+dari+awal.", http.StatusSeeOther)
		return
	}
	user, err := a.Store.UserByID(r.Context(), ch.UserID)
	if err != nil || !user.IsActive {
		_ = a.Store.DeleteLoginChallenge(r.Context(), hash)
		a.clearChallengeCookie(w, r)
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	renderErr := func(msg string, status int) {
		p := a.page(w, r, "Verifikasi 2FA — JuGoBlog")
		p.Error = msg
		a.render(w, "login_2fa", login2FAData{Page: p}, status)
	}
	if a.limiter.blocked(r, user.Username) {
		renderErr("Terlalu banyak percobaan gagal. Coba lagi 15 menit lagi.", http.StatusTooManyRequests)
		return
	}
	state, err := a.Store.TOTPState(r.Context(), user.ID)
	if err != nil || !state.Enabled() {
		// 2FA dimatikan di tengah jalan: challenge tidak relevan lagi.
		_ = a.Store.DeleteLoginChallenge(r.Context(), hash)
		a.clearChallengeCookie(w, r)
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	okCode, method, replay := a.verifySecondFactor(r, user, state, r.FormValue("code"))
	if !okCode {
		a.limiter.recordFail(r, user.Username)
		attempts, _ := a.Store.IncrementChallengeAttempts(r.Context(), hash)
		detail := "kode 2FA salah"
		if replay {
			detail = "kode TOTP replay ditolak"
		}
		a.audit(r, user, "", "login.2fa_failed", "user", user.ID, user.Username, detail)
		if attempts >= challengeMaxTries {
			_ = a.Store.DeleteLoginChallenge(r.Context(), hash)
			a.clearChallengeCookie(w, r)
			http.Redirect(w, r, "/admin/login?error=Terlalu+banyak+kode+salah.+Login+lagi+dari+awal.", http.StatusSeeOther)
			return
		}
		msg := "Kode salah. Periksa aplikasi authenticator, atau pakai kode pemulihan."
		if replay {
			msg = "Kode itu sudah pernah dipakai. Tunggu kode berikutnya."
		}
		renderErr(msg, http.StatusUnauthorized)
		return
	}
	_ = a.Store.DeleteLoginChallenge(r.Context(), hash)
	a.clearChallengeCookie(w, r)
	a.limiter.reset(r, user.Username)
	if err := a.createSession(w, r, user); err != nil {
		a.serverError(w, "buat session", err)
		return
	}
	a.audit(r, user, "", "login.2fa_success", "user", user.ID, user.Username, "metode: "+method)
	a.audit(r, user, "", "login.success", "user", user.ID, user.Username, "login dengan 2FA ("+method+")")
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

// createSession membuat sesi penuh + cookie (dipakai login biasa dan
// login 2FA setelah kode lolos).
func (a *App) createSession(w http.ResponseWriter, r *http.Request, user models.User) error {
	// Login berhasil (password saja atau setelah 2FA): catat waktu
	// login terakhir untuk daftar Pengguna & Role. Best-effort.
	_ = a.Store.TouchLastLogin(r.Context(), user.ID, time.Now().In(models.Jakarta))
	sessionID := randomHex(32)
	expires := time.Now().In(models.Jakarta).Add(7 * 24 * time.Hour)
	if err := a.Store.CreateSession(r.Context(), TokenHash(sessionID), user.ID, expires); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: sessionID, Path: "/",
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r),
		MaxAge: 7 * 24 * 3600,
	})
	return nil
}

// --- Halaman Audit Log --------------------------------------------------

type auditData struct {
	Page
	Entries    []models.AuditEntry
	Actions    []string
	Filter     string
	Query      string
	Total      int
	PageNum    int
	TotalPages int
	PrevPage   int
	NextPage   int
}

const auditPerPage = 50

// AuditLog halaman /admin/audit (khusus admin): tabel kejadian dengan
// filter aksi, pencarian username/objek, paginasi 50 per halaman.
func (a *App) AuditLog(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.requireAdmin(w, r); !ok {
		return
	}
	q := r.URL.Query()
	action := strings.TrimSpace(q.Get("action"))
	query := strings.TrimSpace(q.Get("q"))
	pageNum, _ := strconv.Atoi(q.Get("page"))
	if pageNum < 1 {
		pageNum = 1
	}
	entries, total, err := a.Store.ListAudit(r.Context(), action, query,
		auditPerPage, (pageNum-1)*auditPerPage)
	if err != nil {
		a.serverError(w, "audit log", err)
		return
	}
	actions, _ := a.Store.AuditActions(r.Context())
	totalPages := (total + auditPerPage - 1) / auditPerPage
	if totalPages < 1 {
		totalPages = 1
	}
	page := a.page(w, r, "Audit Log — JuGoBlog")
	page.Active = "audit"
	data := auditData{
		Page: page, Entries: entries, Actions: actions,
		Filter: action, Query: query, Total: total,
		PageNum: pageNum, TotalPages: totalPages,
	}
	if pageNum > 1 {
		data.PrevPage = pageNum - 1
	}
	if pageNum < totalPages {
		data.NextPage = pageNum + 1
	}
	a.render(w, "admin_audit", data, http.StatusOK)
}

package controllers

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/junandia/jugoblog/internal/models"
)

const sessionCookie = "jugoblog_session"
const csrfCookie = "jugoblog_csrf"

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// ensureCSRF memastikan cookie CSRF ada dan mengembalikan tokennya
// untuk ditanam di form (double-submit cookie).
func ensureCSRF(w http.ResponseWriter, r *http.Request) string {
	if c, err := r.Cookie(csrfCookie); err == nil && c.Value != "" {
		return c.Value
	}
	token := randomHex(32)
	http.SetCookie(w, &http.Cookie{
		Name: csrfCookie, Value: token, Path: "/",
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r),
		MaxAge: 7 * 24 * 3600,
	})
	return token
}

func validCSRF(r *http.Request) bool {
	c, err := r.Cookie(csrfCookie)
	if err != nil || c.Value == "" {
		return false
	}
	sent := r.FormValue("csrf")
	return subtle.ConstantTimeCompare([]byte(c.Value), []byte(sent)) == 1
}

// RequireCSRF menolak POST admin tanpa token CSRF yang cocok.
func (a *App) RequireCSRF(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			// Batasi body SEBELUM FormValue mem-parse multipart ke
			// disk; upload gambar/import boleh lebih besar.
			limit := int64(1 << 20)
			if strings.HasPrefix(r.URL.Path, "/admin/media") ||
				strings.HasPrefix(r.URL.Path, "/admin/import") ||
				strings.HasPrefix(r.URL.Path, "/admin/posts") {
				limit = 25 << 20
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		if r.Method == http.MethodPost && !validCSRF(r) {
			http.Error(w, "token CSRF tidak valid, muat ulang halaman", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

func (a *App) currentUser(r *http.Request) (models.User, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return models.User{}, false
	}
	u, err := a.Store.UserBySession(r.Context(), TokenHash(c.Value))
	if err != nil {
		// Sesi lama (sebelum hash) masih plaintext di DB; terima
		// sekali lalu barisnya diganti hash oleh UserBySession.
		u, err = a.Store.UserBySessionLegacy(r.Context(), c.Value, TokenHash(c.Value))
	}
	if err != nil {
		return models.User{}, false
	}
	return u, true
}

// Matriks role (ditegakkan server-side di route + handler):
//   - admin: penuh, termasuk Sistem, Pengguna & Role, Audit,
//     Monitoring, Redirect.
//   - editor: artikel/media/kategori/tag semua user, tanpa menu admin.
//   - author: hanya artikel/media sendiri, artikel draft/menunggu review.
func isAdminUser(u models.User) bool { return u.Role == models.RoleAdmin }

// canManageContent true untuk admin/editor: mengelola konten semua user.
func canManageContent(u models.User) bool {
	return u.Role == models.RoleAdmin || u.Role == models.RoleEditor
}

// canAccessPost: admin/editor semua artikel, author hanya miliknya.
func canAccessPost(u models.User, post models.Post) bool {
	return canManageContent(u) || post.AuthorID == u.ID
}

// canAccessMedia: admin/editor semua media, author hanya upload sendiri.
func canAccessMedia(u models.User, media models.Media) bool {
	return canManageContent(u) || media.UploadedBy == u.ID
}

func forbid(w http.ResponseWriter) {
	http.Error(w, "akses ditolak untuk role Anda", http.StatusForbidden)
}

// RequireRole middleware route per role; role di luar daftar
// mendapat 403, belum login diarahkan ke login.
func (a *App) RequireRole(roles ...string) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			user, ok := a.currentUser(r)
			if !ok {
				http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
				return
			}
			for _, role := range roles {
				if user.Role == role {
					next(w, r)
					return
				}
			}
			forbid(w)
		}
	}
}

// RequireAdminRole middleware route khusus admin (Sistem, Monitoring,
// Audit, Redirect, Pengguna & Role). Editor/author mendapat 403.
func (a *App) RequireAdminRole(next http.HandlerFunc) http.HandlerFunc {
	return a.RequireRole(models.RoleAdmin)(next)
}

// RequireAuth melindungi halaman admin: belum login -> redirect login.
func (a *App) RequireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := a.currentUser(r); !ok {
			http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
			return
		}
		next(w, r)
	}
}

func hashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(b), err
}

// HashPassword diekspor untuk cmd seed.
func HashPassword(password string) (string, error) { return hashPassword(password) }

// loginLimiter membatasi percobaan login gagal: maks 5 per 15 menit
// per kombinasi IP+username.
type loginLimiter struct {
	mu       sync.Mutex
	attempts map[string][]time.Time
	now      func() time.Time
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{attempts: map[string][]time.Time{}, now: time.Now}
}

func (l *loginLimiter) key(r *http.Request, username string) string {
	ip := r.Header.Get("CF-Connecting-IP")
	if ip == "" {
		ip, _, _ = net.SplitHostPort(r.RemoteAddr)
	}
	return ip + "|" + strings.ToLower(username)
}

func (l *loginLimiter) blocked(r *http.Request, username string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := l.now().Add(-15 * time.Minute)
	var recent []time.Time
	for _, t := range l.attempts[l.key(r, username)] {
		if t.After(cutoff) {
			recent = append(recent, t)
		}
	}
	l.attempts[l.key(r, username)] = recent
	return len(recent) >= 5
}

func (l *loginLimiter) recordFail(r *http.Request, username string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// Sapu kunci kedaluwarsa agar map tidak tumbuh tanpa batas oleh
	// username/IP acak; batasi total kunci sebagai pengaman memori.
	if len(l.attempts) > 4096 {
		cutoff := l.now().Add(-15 * time.Minute)
		for k, ts := range l.attempts {
			alive := ts[:0]
			for _, t := range ts {
				if t.After(cutoff) {
					alive = append(alive, t)
				}
			}
			if len(alive) == 0 {
				delete(l.attempts, k)
			} else {
				l.attempts[k] = alive
			}
		}
	}
	k := l.key(r, username)
	l.attempts[k] = append(l.attempts[k], l.now())
}

func (l *loginLimiter) reset(r *http.Request, username string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, l.key(r, username))
}

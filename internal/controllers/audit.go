package controllers

// Helper audit log: mencatat siapa melakukan apa ke tabel audit_logs.
// Kegagalan insert hanya dicatat ke log server dan tidak pernah
// menggagalkan aksi utama. Password, secret TOTP, dan kode pemulihan
// tidak boleh masuk ke details/label.

import (
	"log"
	"net"
	"net/http"
	"strings"

	"github.com/junandia/jugoblog/internal/models"
)

// clientIP mengambil IP klien: CF-Connecting-IP bila ada dan valid
// (konsisten dengan login limiter; staging di belakang Cloudflare),
// fallback alamat koneksi langsung. Catatan: header ini bisa dipalsu
// bila origin dapat diakses langsung tanpa Cloudflare — staging
// dilindungi UFW sehingga hanya Cloudflare yang bisa menjangkau
// origin; di deployment lain tanpa proxy tepercaya, perlakukan IP
// audit sebagai petunjuk, bukan bukti mutlak.
func clientIP(r *http.Request) string {
	if ip := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); ip != "" {
		if net.ParseIP(ip) != nil {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

// audit mencatat kejadian atas nama user login. user boleh kosong
// (mis. login gagal) asal username snapshot diisi.
func (a *App) audit(r *http.Request, user models.User, username, action, objectType string, objectID int64, label, details string) {
	if username == "" {
		username = user.Username
	}
	entry := models.AuditEntry{
		UserID:      user.ID,
		Username:    truncate(username, 60),
		Action:      truncate(action, 60),
		ObjectType:  truncate(objectType, 40),
		ObjectID:    objectID,
		ObjectLabel: truncate(label, 255),
		IPAddress:   truncate(clientIP(r), 45),
		Details:     truncate(details, 1000),
	}
	if err := a.Store.InsertAudit(r.Context(), entry); err != nil {
		log.Printf("audit %s oleh %s gagal dicatat: %v", action, username, err)
	}
}

// auditCurrent mencatat kejadian atas nama user sesi saat ini.
func (a *App) auditCurrent(r *http.Request, action, objectType string, objectID int64, label, details string) {
	user, _ := a.currentUser(r)
	if objectType == "user" && objectID == 0 {
		objectID = user.ID
		if label == "" {
			label = user.Username
		}
	}
	a.audit(r, user, "", action, objectType, objectID, label, details)
}

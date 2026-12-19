package controllers

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/junandia/jugoblog/internal/models"
)

func clientIPHash(r *http.Request) string {
	ip := r.RemoteAddr
	if h, _, err := net.SplitHostPort(ip); err == nil {
		ip = h
	}
	sum := sha256.Sum256([]byte(ip))
	return hex.EncodeToString(sum[:])
}

func (a *App) SubmitCommentLang(lang string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lang = models.NormalizeLanguage(lang)
		slug := r.PathValue("slug")
		back := langPrefix(lang) + "/" + slug + "/"
		post, err := a.Store.PostBySlugLang(r.Context(), slug, lang)
		if err != nil || post.Type != "post" {
			a.NotFound(w, r)
			return
		}
		if v, _ := a.Store.GetSetting(r.Context(), "comments_enabled"); v == "0" {
			http.Redirect(w, r, back+"?error="+url.QueryEscape("Komentar dimatikan"), http.StatusSeeOther)
			return
		}
		// Honeypot: bot mengisi field tersembunyi "website".
		if strings.TrimSpace(r.FormValue("website")) != "" {
			http.Redirect(w, r, back+"?flash="+url.QueryEscape("Komentar diterima"), http.StatusSeeOther)
			return
		}
		name := strings.TrimSpace(r.FormValue("name"))
		email := strings.TrimSpace(r.FormValue("email"))
		body := strings.TrimSpace(r.FormValue("body"))
		parentID, _ := strconv.ParseInt(r.FormValue("parent_id"), 10, 64)
		if name == "" || len(name) > 100 || len(body) < 2 || len(body) > 4000 {
			http.Redirect(w, r, back+"?error="+url.QueryEscape("Nama dan komentar wajib diisi (maks 4000 karakter)"), http.StatusSeeOther)
			return
		}
		if _, err := mail.ParseAddress(email); err != nil {
			http.Redirect(w, r, back+"?error="+url.QueryEscape("Email tidak valid"), http.StatusSeeOther)
			return
		}
		ipHash := clientIPHash(r)
		if a.Store.RecentCommentsByIP(r.Context(), ipHash, time.Now().Add(-10*time.Minute)) >= 5 {
			http.Redirect(w, r, back+"?error="+url.QueryEscape("Terlalu banyak komentar, coba lagi nanti"), http.StatusSeeOther)
			return
		}
		score := models.SpamScore(name, email, body)
		status := "pending"
		if score >= 6 {
			status = "spam"
		} else if v, _ := a.Store.GetSetting(r.Context(), "comments_moderation"); v == "0" && score < 3 {
			status = "approved"
		}
		ua := r.UserAgent()
		if len(ua) > 255 {
			ua = ua[:255]
		}
		id, err := a.Store.CreateComment(r.Context(), models.Comment{
			PostID: post.ID, ParentID: parentID, AuthorName: name, AuthorEmail: email,
			Body: body, Status: status, SpamScore: score, IPHash: ipHash, UserAgent: ua,
		})
		if err != nil {
			a.serverError(w, "komentar", err)
			return
		}
		a.audit(r, models.User{}, "publik", "comment.create", "comment", id, post.Title, "status: "+status)
		msg := "Komentar terkirim dan menunggu moderasi"
		if status == "approved" {
			msg = "Komentar terbit"
			a.InvalidatePageCache()
		}
		http.Redirect(w, r, back+"?flash="+url.QueryEscape(msg)+"#komentar", http.StatusSeeOther)
	}
}

type adminCommentsData struct {
	Page
	Comments   []models.Comment
	Status     string
	Counts     map[string]int
	Enabled    bool
	Moderation bool
}

func (a *App) AdminComments(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	comments, err := a.Store.ListCommentsAdmin(r.Context(), status)
	if err != nil {
		a.serverError(w, "admin komentar", err)
		return
	}
	p := a.page(w, r, "Komentar — JuGoBlog")
	p.Active = "comments"
	enabled, _ := a.Store.GetSetting(r.Context(), "comments_enabled")
	moderation, _ := a.Store.GetSetting(r.Context(), "comments_moderation")
	a.render(w, "admin_comments", adminCommentsData{
		Page: p, Comments: comments, Status: status, Counts: a.Store.CommentCounts(r.Context()),
		Enabled: enabled != "0", Moderation: moderation != "0",
	}, http.StatusOK)
}

func (a *App) AdminCommentAction(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	action := r.FormValue("action")
	var err error
	switch action {
	case "approved", "pending", "spam", "trash":
		err = a.Store.SetCommentStatus(r.Context(), id, action)
	case "delete":
		err = a.Store.DeleteComment(r.Context(), id)
	default:
		http.Error(w, "aksi tidak dikenal", http.StatusBadRequest)
		return
	}
	if err != nil {
		a.serverError(w, "moderasi komentar", err)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "comment."+action, "comment", id, "", "")
	http.Redirect(w, r, "/admin/comments?flash=Komentar+diperbarui", http.StatusSeeOther)
}

func (a *App) AdminCommentSettings(w http.ResponseWriter, r *http.Request) {
	vals := map[string]string{"comments_enabled": "0", "comments_moderation": "0"}
	if r.FormValue("enabled") == "1" {
		vals["comments_enabled"] = "1"
	}
	if r.FormValue("moderation") == "1" {
		vals["comments_moderation"] = "1"
	}
	if err := a.Store.SetSettings(r.Context(), vals); err != nil {
		a.serverError(w, "pengaturan komentar", err)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "comment.settings", "settings", 0, "komentar", "")
	http.Redirect(w, r, "/admin/comments?flash=Pengaturan+komentar+tersimpan", http.StatusSeeOther)
}

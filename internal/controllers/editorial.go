package controllers

// Workflow editorial + kalender konten multi-author (kartu #61).
//
// Status artikel: draft -> pending (menunggu review) -> approved
// (disetujui) -> scheduled/published; editor/admin bisa meminta
// revisi (pending/approved -> draft). Author hanya boleh draft
// atau pending di SEMUA jalur tulis (form admin, API, MCP) —
// permintaan approved/scheduled/published dari author dipaksa
// draft, jadi author tidak bisa melewati review. Editor/admin
// boleh semua status (termasuk publish langsung dari draft untuk
// artikelnya sendiri, perilaku lama).
//
// Checklist pra-terbit wajib: transisi ke approved/scheduled/
// published untuk artikel (type post) yang belum terbit menjalankan
// SEO checker existing (internal/seocheck); satu saja cek berstatus
// "fail" menolak transisi dengan pesan menyebut item yang gagal.
// Cek "warn" (saran: FAQ, tautan keluar, jumlah kata 300-799, dll)
// tidak memblokir. Halaman (type page) dikecualikan — standar SEO
// artikel tidak berlaku untuk halaman statis. Artikel yang sudah
// published dan tetap published tidak diblokir retroaktif.
// Impor portabel/WordPress (admin, migrasi konten lama) tidak
// melewati gerbang ini; status pending/approved hasil impor tetap
// tidak tampil publik.
//
// Komentar internal + reviewer hanya di panel admin; kalender
// editorial di /admin/calendar (author hanya artikel sendiri).

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/seocheck"
	"github.com/junandia/jugoblog/internal/views"
)

// Status artikel workflow editorial.
const (
	statusDraft     = "draft"
	statusPending   = "pending"
	statusApproved  = "approved"
	statusScheduled = "scheduled"
	statusPublished = "published"
)

// validPostStatus true untuk lima status workflow yang dikenal.
func validPostStatus(s string) bool {
	switch s {
	case statusDraft, statusPending, statusApproved, statusScheduled, statusPublished:
		return true
	}
	return false
}

// authorStatus memaksa status permintaan author ke wilayahnya:
// hanya draft/pending yang dihormati, selain itu draft.
func authorStatus(requested string) string {
	if requested == statusPending {
		return statusPending
	}
	return statusDraft
}

// normalizeStatusForRole menentukan status tersimpan dari permintaan
// satu jalur tulis. requested kosong berarti "tidak diubah":
// status lama dipertahankan bila masih dalam wilayah role, selain
// itu draft (mis. author mengedit artikel approved tanpa menyebut
// status: kembali draft agar perubahan direview ulang).
// ok=false bila editor/admin meminta status tidak dikenal.
func normalizeStatusForRole(user models.User, requested, prev string) (status string, ok bool) {
	if !canManageContent(user) {
		if requested == "" {
			if prev == statusPending {
				return statusPending, true
			}
			return statusDraft, true
		}
		return authorStatus(requested), true
	}
	if requested == "" {
		if validPostStatus(prev) {
			return prev, true
		}
		return statusDraft, true
	}
	if !validPostStatus(requested) {
		return "", false
	}
	return requested, true
}

// seoGateApplies true bila transisi prev -> post.Status wajib
// lolos checklist pra-terbit SEO.
func seoGateApplies(prev string, post models.Post) bool {
	if post.Type == "page" {
		return false
	}
	if prev == statusPublished {
		return false // sudah terbit: edit tidak diblokir retroaktif
	}
	switch post.Status {
	case statusApproved, statusScheduled, statusPublished:
		return true
	}
	return false
}

// checkPrePublishSEO menjalankan SEO checker atas artikel yang akan
// disetujui/dijadwalkan/diterbitkan. Error menyebut tiap cek yang
// berstatus "fail" (label + detail) agar editor tahu persis yang
// harus diperbaiki; artikel tidak disimpan pemanggil bila error.
func (a *App) checkPrePublishSEO(prev string, post models.Post) error {
	if !seoGateApplies(prev, post) {
		return nil
	}
	res := seocheck.Analyze(a.seoInputFromPost(post))
	var gagal []string
	for _, c := range res.Checks {
		if c.Status == "fail" {
			gagal = append(gagal, c.Label+" ("+c.Detail+")")
		}
	}
	if len(gagal) == 0 {
		return nil
	}
	return fmt.Errorf("checklist pra-terbit belum lolos (skor SEO %d/100), perbaiki dulu: %s. "+
		"Simpan sebagai Draft/Menunggu Review bila belum siap",
		res.Score, strings.Join(gagal, "; "))
}

// workflowAuditAction aksi audit untuk transisi status, "" bila
// bukan transisi workflow (status sama / perubahan biasa).
// manager membedakan "minta revisi" editor dari author menarik
// artikelnya sendiri kembali ke draft.
func workflowAuditAction(prev, target string, manager bool) string {
	if prev == target {
		return ""
	}
	switch target {
	case statusPending:
		return "post.submit_review"
	case statusApproved:
		return "post.approve"
	case statusScheduled:
		return "post.schedule"
	case statusPublished:
		return "post.publish"
	case statusDraft:
		if prev == statusPending || prev == statusApproved {
			if manager {
				return "post.request_revision"
			}
			return "post.withdraw_review"
		}
	}
	return ""
}

// auditWorkflow mencatat transisi status workflow ke audit log
// (status lama -> baru). Dipakai form admin, API, MCP, restore
// revisi, dan tombol aksi workflow; ip boleh kosong (form/API
// memakai clientIP request lewat audit/auditCurrent terpisah —
// helper ini untuk jalur tanpa request sesi: MCP).
func (a *App) auditWorkflow(ctx context.Context, user models.User, ip string, post models.Post, prev string) {
	action := workflowAuditAction(prev, post.Status, canManageContent(user))
	if action == "" {
		return
	}
	username := user.Username
	if username == "" {
		username = "api"
	}
	_ = a.Store.InsertAudit(ctx, models.AuditEntry{
		UserID:      user.ID,
		Username:    truncate(username, 60),
		Action:      truncate(action, 60),
		ObjectType:  "post",
		ObjectID:    post.ID,
		ObjectLabel: truncate(post.Title, 255),
		IPAddress:   truncate(ip, 45),
		Details: truncate("status: "+prev+" -> "+post.Status+
			", slug: "+post.Slug, 1000),
	})
}

// auditWorkflowRequest sama dengan auditWorkflow tetapi IP +
// username dari request sesi/token saat ini.
func (a *App) auditWorkflowRequest(r *http.Request, user models.User, post models.Post, prev string) {
	action := workflowAuditAction(prev, post.Status, canManageContent(user))
	if action == "" {
		return
	}
	a.audit(r, user, "", action, "post", post.ID, post.Title,
		"status: "+prev+" -> "+post.Status+", slug: "+post.Slug)
}

// reviewers daftar user aktif editor/admin untuk pilihan reviewer.
func reviewers(users []models.User) []models.User {
	var out []models.User
	for _, u := range users {
		if u.IsActive && canManageContent(u) {
			out = append(out, u)
		}
	}
	return out
}

// loadEditorialPost memuat artikel + cek akses untuk endpoint
// workflow/komentar/reviewer. Menulis respons error sendiri.
func (a *App) loadEditorialPost(w http.ResponseWriter, r *http.Request) (models.Post, models.User, bool) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	post, err := a.Store.GetPostAdmin(r.Context(), id)
	if errors.Is(err, models.ErrPostNotFound) {
		a.NotFound(w, r)
		return models.Post{}, models.User{}, false
	}
	if err != nil {
		a.serverError(w, "workflow editorial", err)
		return models.Post{}, models.User{}, false
	}
	user, ok := a.currentUser(r)
	if !ok || !canAccessPost(user, post) {
		forbid(w)
		return models.Post{}, models.User{}, false
	}
	return post, user, true
}

func editorialRedirect(w http.ResponseWriter, r *http.Request, postID int64, key, msg string) {
	http.Redirect(w, r, "/admin/posts/"+strconv.FormatInt(postID, 10)+
		"/edit?"+key+"="+url.QueryEscape(msg)+"#workflow-editorial",
		http.StatusSeeOther)
}

// PostWorkflowAction tombol aksi workflow di panel editor:
// submit_review (draft -> pending, author pemilik/editor/admin),
// approve (pending -> approved, editor/admin, gerbang SEO),
// request_revision (pending/approved -> draft, editor/admin).
// Aksi bekerja atas artikel TERSIMPAN; perubahan form yang belum
// disimpan tidak ikut — panel mengingatkan untuk simpan dulu.
func (a *App) PostWorkflowAction(w http.ResponseWriter, r *http.Request) {
	post, user, ok := a.loadEditorialPost(w, r)
	if !ok {
		return
	}
	prev := post.Status
	action := r.FormValue("action")
	var target, flash string
	switch action {
	case "submit_review":
		if prev != statusDraft {
			editorialRedirect(w, r, post.ID, "error",
				"Hanya artikel Draft yang bisa dikirim untuk review (status sekarang: "+prev+").")
			return
		}
		target, flash = statusPending, "Artikel dikirim untuk review (Menunggu Review)."
	case "approve":
		if !canManageContent(user) {
			forbid(w)
			return
		}
		if prev != statusPending {
			editorialRedirect(w, r, post.ID, "error",
				"Hanya artikel Menunggu Review yang bisa disetujui (status sekarang: "+prev+").")
			return
		}
		target, flash = statusApproved, "Artikel disetujui. Jadwalkan/terbitkan lewat status Publikasi."
	case "request_revision":
		if !canManageContent(user) {
			forbid(w)
			return
		}
		if prev != statusPending && prev != statusApproved {
			editorialRedirect(w, r, post.ID, "error",
				"Hanya artikel Menunggu Review/Disetujui yang bisa diminta revisi (status sekarang: "+prev+").")
			return
		}
		target, flash = statusDraft, "Artikel dikembalikan ke Draft untuk revisi."
	default:
		editorialRedirect(w, r, post.ID, "error", "Aksi workflow tidak dikenal.")
		return
	}
	post.Status = target
	if err := a.checkPrePublishSEO(prev, post); err != nil {
		editorialRedirect(w, r, post.ID, "error", err.Error())
		return
	}
	post.RevisionAuthorID = user.ID
	if _, err := a.Store.SavePost(r.Context(), post); err != nil {
		a.serverError(w, "workflow editorial", err)
		return
	}
	a.InvalidatePageCache()
	a.auditWorkflowRequest(r, user, post, prev)
	editorialRedirect(w, r, post.ID, "flash", flash)
}

// AssignReviewer menugaskan/melepas reviewer artikel; hanya
// editor/admin, dan reviewer wajib user aktif editor/admin.
func (a *App) AssignReviewer(w http.ResponseWriter, r *http.Request) {
	post, user, ok := a.loadEditorialPost(w, r)
	if !ok {
		return
	}
	if !canManageContent(user) {
		forbid(w)
		return
	}
	reviewerID, _ := strconv.ParseInt(r.FormValue("reviewer_id"), 10, 64)
	reviewerName := ""
	if reviewerID > 0 {
		users, err := a.Store.Users(r.Context())
		if err != nil {
			a.serverError(w, "tugaskan reviewer", err)
			return
		}
		found := false
		for _, u := range reviewers(users) {
			if u.ID == reviewerID {
				found, reviewerName = true, u.DisplayName
			}
		}
		if !found {
			editorialRedirect(w, r, post.ID, "error",
				"Reviewer harus user aktif berperan editor/admin.")
			return
		}
	}
	if err := a.Store.SetPostReviewer(r.Context(), post.ID, reviewerID); err != nil {
		a.serverError(w, "tugaskan reviewer", err)
		return
	}
	details := "reviewer dilepas"
	flash := "Penugasan reviewer dilepas."
	if reviewerID > 0 {
		details = "reviewer: " + reviewerName + " (#" + strconv.FormatInt(reviewerID, 10) + ")"
		flash = "Reviewer ditugaskan: " + reviewerName + "."
	}
	a.auditCurrent(r, "post.assign_reviewer", "post", post.ID, post.Title, details)
	editorialRedirect(w, r, post.ID, "flash", flash)
}

// AddEditorialComment menambah komentar internal artikel. Author
// pemilik artikel dan editor/admin boleh (canAccessPost); author
// lain ditolak. Isi maks 5000 karakter.
func (a *App) AddEditorialComment(w http.ResponseWriter, r *http.Request) {
	post, user, ok := a.loadEditorialPost(w, r)
	if !ok {
		return
	}
	body := strings.TrimSpace(r.FormValue("body"))
	if body == "" {
		editorialRedirect(w, r, post.ID, "error", "Komentar internal tidak boleh kosong.")
		return
	}
	if utf8.RuneCountInString(body) > 5000 {
		editorialRedirect(w, r, post.ID, "error", "Komentar internal maks 5000 karakter.")
		return
	}
	if _, err := a.Store.AddEditorialComment(r.Context(), post.ID, user.ID, body); err != nil {
		a.serverError(w, "komentar internal", err)
		return
	}
	// Audit tanpa isi penuh: cukup potongan awal komentar.
	a.auditCurrent(r, "post.editorial_comment", "post", post.ID, post.Title,
		"komentar internal: "+truncate(body, 120))
	editorialRedirect(w, r, post.ID, "flash", "Komentar internal ditambahkan.")
}

// --- Kalender editorial ---

type calendarDay struct {
	DateLabel string
	Day       int
	IsToday   bool
	Posts     []models.Post
}

type calendarData struct {
	Page
	MonthLabel string
	MonthValue string // YYYY-MM untuk input month + tautan
	PrevURL    string
	NextURL    string
	Days       []calendarDay
	Total      int
	Categories []models.Category
	Authors    []models.User
	CategoryID int64
	AuthorID   int64
	CanManage  bool
}

// EditorialCalendar GET /admin/calendar?month=YYYY-MM&category=&author=
// Author hanya melihat artikel sendiri (filter author diabaikan
// untuknya); editor/admin semua + boleh filter kategori/author.
func (a *App) EditorialCalendar(w http.ResponseWriter, r *http.Request) {
	user, _ := a.currentUser(r)
	now := time.Now().In(models.Jakarta)
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, models.Jakarta)
	if v := strings.TrimSpace(r.URL.Query().Get("month")); v != "" {
		if t, err := time.ParseInLocation("2006-01", v, models.Jakarta); err == nil {
			month = t
		}
	}
	categoryID, _ := strconv.ParseInt(r.URL.Query().Get("category"), 10, 64)
	authorID, _ := strconv.ParseInt(r.URL.Query().Get("author"), 10, 64)
	canManage := canManageContent(user)
	if !canManage {
		authorID = user.ID
	}
	next := month.AddDate(0, 1, 0)
	posts, err := a.Store.EditorialCalendarPosts(r.Context(), month, next, categoryID, authorID)
	if err != nil {
		a.serverError(w, "kalender editorial", err)
		return
	}
	byDay := map[int][]models.Post{}
	for _, p := range posts {
		d := p.PublishedAt.In(models.Jakarta).Day()
		byDay[d] = append(byDay[d], p)
	}
	daysInMonth := next.AddDate(0, 0, -1).Day()
	days := make([]calendarDay, 0, daysInMonth)
	for d := 1; d <= daysInMonth; d++ {
		date := time.Date(month.Year(), month.Month(), d, 0, 0, 0, 0, models.Jakarta)
		days = append(days, calendarDay{
			DateLabel: views.HariTanggalID(date),
			Day:       d,
			IsToday:   date.Year() == now.Year() && date.Month() == now.Month() && d == now.Day(),
			Posts:     byDay[d],
		})
	}
	cats, _ := a.Store.Categories(r.Context())
	var authors []models.User
	if canManage {
		authors, _ = a.Store.Users(r.Context())
	}
	monthURL := func(t time.Time) string {
		q := url.Values{"month": {t.Format("2006-01")}}
		if categoryID > 0 {
			q.Set("category", strconv.FormatInt(categoryID, 10))
		}
		if canManage && authorID > 0 {
			q.Set("author", strconv.FormatInt(authorID, 10))
		}
		return "/admin/calendar?" + q.Encode()
	}
	page := a.page(w, r, "Kalender Editorial — JuGoBlog")
	page.Active = "calendar"
	a.render(w, "admin_calendar", calendarData{
		Page:       page,
		MonthLabel: views.TanggalID(month)[2:], // buang "1 " di depan: "Desember 2026"
		MonthValue: month.Format("2006-01"),
		PrevURL:    monthURL(month.AddDate(0, -1, 0)),
		NextURL:    monthURL(next),
		Days:       days,
		Total:      len(posts),
		Categories: cats,
		Authors:    authors,
		CategoryID: categoryID,
		AuthorID:   authorID,
		CanManage:  canManage,
	}, http.StatusOK)
}

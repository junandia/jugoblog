package controllers

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/junandia/jugoblog/internal/models"
)

// requireScope memeriksa Bearer token + scope; membalas JSON error.
func (a *App) requireScope(w http.ResponseWriter, r *http.Request, scope string) bool {
	_, ok := a.requirePrincipal(w, r, scope)
	return ok
}

// requirePrincipal memeriksa Bearer token + scope dan mengembalikan
// identitas pemilik token. RBAC REST wajib memakai principal ini
// (temuan pentest H1 19 Des 2026: REST sebelumnya hanya memeriksa
// scope, sehingga token author bisa publish dan mengubah/menghapus
// artikel user lain, tidak seperti web UI dan MCP).
func (a *App) requirePrincipal(w http.ResponseWriter, r *http.Request, scope string) (models.APITokenPrincipal, bool) {
	token := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	principal, ok := a.Store.APITokenPrincipal(r.Context(), TokenHash(token))
	if token == "" || !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "token tidak valid"})
		return models.APITokenPrincipal{}, false
	}
	if !models.HasScope(principal.Token.Scopes, scope) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "scope tidak cukup: butuh " + scope})
		return models.APITokenPrincipal{}, false
	}
	return principal, true
}

func postJSON(a *App, p models.Post) map[string]any {
	tags := []string{}
	for _, t := range p.Tags {
		tags = append(tags, t.Slug)
	}
	var series any
	if p.SeriesID > 0 {
		series = map[string]any{
			"id": p.SeriesID, "slug": p.SeriesSlug, "title": p.SeriesTitle,
			"order": p.SeriesOrder, "url": a.absURL(p.SeriesURLPath()),
		}
	}
	return map[string]any{
		"id": p.ID, "title": p.Title, "slug": p.Slug, "excerpt": p.Excerpt,
		"series":  series,
		"content": p.ContentHTML, "status": p.Status, "type": p.Type,
		"language": p.Lang(), "url": a.absURL(p.URLPath()),
		"author": p.AuthorSlug, "category": p.CategorySlug, "tags": tags,
		"published_at": p.PublishedAt.Format(time.RFC3339),
		"meta_title":   p.MetaTitle, "meta_description": p.MetaDescription,
	}
}

func (a *App) APIv1ListPosts(w http.ResponseWriter, r *http.Request) {
	if !a.requireScope(w, r, "posts:read") {
		return
	}
	lang := models.NormalizeLanguage(r.URL.Query().Get("lang"))
	posts, err := a.Store.PublishedPostsCtxLang(r.Context(), 50, lang)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "gagal membaca artikel"})
		return
	}
	out := []map[string]any{}
	for _, p := range posts {
		out = append(out, postJSON(a, p))
	}
	writeJSON(w, 200, map[string]any{"data": out})
}
func (a *App) APIv1GetPost(w http.ResponseWriter, r *http.Request) {
	if !a.requireScope(w, r, "posts:read") {
		return
	}
	lang := models.NormalizeLanguage(r.URL.Query().Get("lang"))
	p, err := a.Store.PostBySlugLang(r.Context(), r.PathValue("slug"), lang)
	if err != nil {
		writeJSON(w, 404, map[string]string{"error": "artikel tidak ditemukan"})
		return
	}
	writeJSON(w, 200, map[string]any{"data": postJSON(a, p)})
}
func (a *App) APIv1CreatePost(w http.ResponseWriter, r *http.Request) {
	// APICreatePost menegakkan scope posts:write + RBAC pemilik token.
	a.APICreatePost(w, r)
}
func (a *App) APIv1UpdatePost(w http.ResponseWriter, r *http.Request) {
	principal, ok := a.requirePrincipal(w, r, "posts:write")
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	post, err := a.Store.GetPostAdmin(r.Context(), id)
	if err != nil {
		writeJSON(w, 404, map[string]string{"error": "artikel tidak ditemukan"})
		return
	}
	if !canAccessPost(principal.User, post) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "artikel bukan milik Anda"})
		return
	}
	prevStatus := post.Status
	var req apiPostRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&req); err != nil {
		writeJSON(w, 400, map[string]string{"error": "JSON tidak valid"})
		return
	}
	if req.Title != "" {
		post.Title = req.Title
	}
	if req.Excerpt != "" {
		post.Excerpt = req.Excerpt
	}
	if req.Content != "" {
		post.ContentHTML = req.Content
	}
	if req.Status != "" {
		if !validPostStatus(req.Status) {
			writeJSON(w, 422, map[string]string{"error": "status hanya draft/pending/approved/scheduled/published"})
			return
		}
		post.Status = req.Status
	}
	if req.PublishedAt != "" {
		t, err := parseAPITime(req.PublishedAt)
		if err != nil {
			writeJSON(w, 422, map[string]string{"error": "published_at tidak valid"})
			return
		}
		post.PublishedAt = t
	}
	if req.MetaTitle != "" {
		post.MetaTitle = req.MetaTitle
	}
	if req.MetaDescription != "" {
		post.MetaDescription = req.MetaDescription
	}
	if req.FocusKeyword != "" {
		post.FocusKeyword = req.FocusKeyword
	}
	if req.CanonicalURL != "" {
		post.CanonicalURL = req.CanonicalURL
	}
	// RBAC sama dengan web UI/MCP: author hanya artikelnya sendiri
	// dan hanya draft/pending (tidak bisa approve/publish/jadwal/
	// page); tanpa status di request, pending dipertahankan.
	if !canManageContent(principal.User) {
		post.AuthorID = principal.User.ID
		status, _ := normalizeStatusForRole(principal.User, req.Status, prevStatus)
		post.Status = status
		post.Type = "post"
	}
	if req.FeaturedImageID > 0 {
		media, err := a.Store.GetMedia(r.Context(), req.FeaturedImageID)
		if err != nil || !canAccessMedia(principal.User, media) {
			writeJSON(w, 422, map[string]string{"error": "featured_image_id tidak dikenal atau bukan media Anda"})
			return
		}
		post.FeaturedImageID = media.ID
		post.FeaturedImageURL = media.FilePath
		post.FeaturedImageAlt = media.AltText
	}
	if err := a.applySeriesRequest(r, &post, req); err != nil {
		writeJSON(w, 422, map[string]string{"error": err.Error()})
		return
	}
	if post.Status == "scheduled" && post.PublishedAt.IsZero() {
		writeJSON(w, 422, map[string]string{"error": "scheduled wajib published_at"})
		return
	}
	// Checklist pra-terbit SEO untuk approved/scheduled/published
	// dari status belum terbit.
	if err := a.checkPrePublishSEO(prevStatus, post); err != nil {
		writeJSON(w, 422, map[string]string{"error": err.Error()})
		return
	}
	post.RevisionAuthorID = principal.User.ID
	if _, err := a.Store.SavePost(r.Context(), post); err != nil {
		writeJSON(w, 422, map[string]string{"error": err.Error()})
		return
	}
	a.InvalidatePageCache()
	if saved, err := a.Store.GetPostAdmin(r.Context(), post.ID); err == nil {
		post = saved
	}
	a.auditWorkflowRequest(r, principal.User, post, prevStatus)
	a.EmitWebhook(r.Context(), "post.updated", post)
	if post.Status == "published" && prevStatus != "published" {
		a.EmitWebhook(r.Context(), "post.published", post)
	}
	writeJSON(w, 200, map[string]any{"data": postJSON(a, post)})
}
func (a *App) APIv1DeletePost(w http.ResponseWriter, r *http.Request) {
	principal, ok := a.requirePrincipal(w, r, "posts:delete")
	if !ok {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	post, err := a.Store.GetPostAdmin(r.Context(), id)
	if err != nil {
		writeJSON(w, 404, map[string]string{"error": "artikel tidak ditemukan"})
		return
	}
	if !canAccessPost(principal.User, post) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "artikel bukan milik Anda"})
		return
	}
	if err := a.Store.DeletePost(r.Context(), id); err != nil {
		writeJSON(w, 500, map[string]string{"error": "gagal menghapus"})
		return
	}
	a.InvalidatePageCache()
	a.EmitWebhook(r.Context(), "post.deleted", post)
	writeJSON(w, 200, map[string]bool{"ok": true})
}
func (a *App) APIv1Categories(w http.ResponseWriter, r *http.Request) {
	if !a.requireScope(w, r, "posts:read") {
		return
	}
	cats, _ := a.Store.Categories(r.Context())
	out := []map[string]any{}
	for _, c := range cats {
		out = append(out, map[string]any{"id": c.ID, "slug": c.Slug, "name": c.Name, "description": c.Description})
	}
	writeJSON(w, 200, map[string]any{"data": out})
}
func (a *App) APIv1Tags(w http.ResponseWriter, r *http.Request) {
	if !a.requireScope(w, r, "posts:read") {
		return
	}
	tags, _ := a.Store.Tags(r.Context())
	out := []map[string]any{}
	for _, t := range tags {
		out = append(out, map[string]any{"id": t.ID, "slug": t.Slug, "name": t.Name})
	}
	writeJSON(w, 200, map[string]any{"data": out})
}

// APIv1Series daftar seri artikel (scope posts:read); ?lang=id|en
// memfilter bahasa. Penetapan seri lewat series_slug saat
// membuat/mengedit artikel.
func (a *App) APIv1Series(w http.ResponseWriter, r *http.Request) {
	if !a.requireScope(w, r, "posts:read") {
		return
	}
	lang := r.URL.Query().Get("lang")
	if lang != "id" && lang != "en" {
		lang = ""
	}
	list, err := a.Store.ListSeries(r.Context(), lang)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": "gagal membaca seri"})
		return
	}
	out := []map[string]any{}
	for _, sr := range list {
		out = append(out, map[string]any{
			"id": sr.ID, "slug": sr.Slug, "language": sr.Lang(),
			"title": sr.Title, "description": sr.Description,
			"post_count": sr.PostCount, "url": a.absURL(sr.URLPath()),
		})
	}
	writeJSON(w, 200, map[string]any{"data": out})
}

// EmitWebhook mengantrekan event bertanda tangan ke webhook aktif.
func (a *App) EmitWebhook(ctx context.Context, event string, post models.Post) {
	payload, _ := json.Marshal(map[string]any{
		"event": event, "site": a.Cfg.SiteURL, "post": postJSON(a, post),
		"sent_at": time.Now().In(models.Jakarta).Format(time.RFC3339),
	})
	a.Store.QueueWebhookEvent(ctx, event, string(payload))
}

// ProcessDueWebhooks mengirim antrean webhook (retry maks 5x).
func (a *App) ProcessDueWebhooks(ctx context.Context) string {
	if a.Store.DB == nil {
		return "database belum tersambung"
	}
	due, err := a.Store.DueDeliveries(ctx, time.Now().In(models.Jakarta))
	if err != nil {
		return "gagal membaca antrean webhook"
	}
	sent := 0
	for _, d := range due {
		var payload any
		_ = json.Unmarshal([]byte(d.Payload), &payload)
		if err := a.postWebhook(ctx, d.WebhookURL, d.Secret, payload); err != nil {
			a.Store.MarkDelivery(ctx, d.ID, false, err.Error())
		} else {
			a.Store.MarkDelivery(ctx, d.ID, true, "")
			sent++
		}
	}
	return "Webhook terkirim: " + strconv.Itoa(sent)
}

type adminAPIData struct {
	Page
	Tokens     []models.APIToken
	Webhooks   []models.Webhook
	Deliveries []models.WebhookDelivery
	NewToken   string
	Users      []models.User
	Scopes     []string
}

func (a *App) renderAdminAPI(w http.ResponseWriter, r *http.Request, newToken string) {
	tokens, _ := a.Store.ListAPITokens(r.Context())
	hooks, _ := a.Store.ListWebhooks(r.Context())
	deliveries, _ := a.Store.ListDeliveries(r.Context())
	users, _ := a.Store.Users(r.Context())
	p := a.page(w, r, "API, MCP & Webhook — JuGoBlog")
	p.Active = "api"
	a.render(w, "admin_api", adminAPIData{Page: p, Tokens: tokens, Webhooks: hooks, Deliveries: deliveries, NewToken: newToken, Users: users, Scopes: MCPScopeOptions}, http.StatusOK)
}
func (a *App) AdminAPI(w http.ResponseWriter, r *http.Request) { a.renderAdminAPI(w, r, "") }
func (a *App) AdminCreateAPIToken(w http.ResponseWriter, r *http.Request) {
	token := "jb_" + randomHex(24)
	scopes := NormalizeScopes(r.Form["scopes"])
	if scopes == "" {
		scopes = "posts:read"
	}
	ownerID, _ := strconv.ParseInt(r.FormValue("user_id"), 10, 64)
	if ownerID <= 0 {
		if user, ok := a.currentUser(r); ok {
			ownerID = user.ID
		}
	}
	id, err := a.Store.CreateAPITokenForUser(r.Context(), strings.TrimSpace(r.FormValue("name")), TokenHash(token), scopes, ownerID)
	if err != nil {
		a.serverError(w, "buat token API", err)
		return
	}
	a.auditCurrent(r, "api.token_create", "api_token", id, r.FormValue("name"), scopes)
	a.renderAdminAPI(w, r, token)
}
func (a *App) AdminRevokeAPIToken(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	_ = a.Store.RevokeAPIToken(r.Context(), id)
	a.auditCurrent(r, "api.token_revoke", "api_token", id, "", "")
	http.Redirect(w, r, "/admin/api?flash=Token+dicabut", http.StatusSeeOther)
}
func (a *App) AdminSaveWebhook(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	events := strings.Join(r.Form["events"], ",")
	if events == "" {
		events = "post.published"
	}
	whID, err := a.Store.SaveWebhook(r.Context(), models.Webhook{
		ID: id, Name: strings.TrimSpace(r.FormValue("name")), URL: strings.TrimSpace(r.FormValue("url")),
		Secret: r.FormValue("secret"), Events: events, Active: r.FormValue("active") == "1",
	})
	if err != nil {
		a.serverError(w, "simpan webhook", err)
		return
	}
	a.auditCurrent(r, "webhook.save", "webhook", whID, r.FormValue("name"), events)
	http.Redirect(w, r, "/admin/api?flash=Webhook+tersimpan", http.StatusSeeOther)
}
func (a *App) AdminWebhookToggle(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	active := r.FormValue("active") == "1"
	_ = a.Store.SetWebhookActive(r.Context(), id, active)
	a.auditCurrent(r, "webhook.toggle", "webhook", id, "", strconv.FormatBool(active))
	http.Redirect(w, r, "/admin/api?flash=Webhook+diperbarui", http.StatusSeeOther)
}
func (a *App) AdminWebhookDelete(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	_ = a.Store.DeleteWebhook(r.Context(), id)
	http.Redirect(w, r, "/admin/api?flash=Webhook+dihapus", http.StatusSeeOther)
}
func (a *App) AdminProcessWebhooks(w http.ResponseWriter, r *http.Request) {
	summary := a.ProcessDueWebhooks(r.Context())
	http.Redirect(w, r, "/admin/api?flash="+strings.ReplaceAll(summary, " ", "+"), http.StatusSeeOther)
}

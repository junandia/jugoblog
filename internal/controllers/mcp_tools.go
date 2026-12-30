package controllers

// Definisi + eksekusi tools/resources/prompts MCP JuGoBlog.
// Setiap tool memetakan satu scope token; RBAC user pemilik token
// ditegakkan lagi di handler (author hanya konten sendiri dan
// hanya draft/pending, komentar/analytics admin-editor, redirect/newsletter
// admin). Isi HTML artikel disanitasi Store.SavePost (allowlist
// yang sama dengan editor). Semua tools/call diaudit tanpa argumen.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/junandia/jugoblog/internal/htmlsanitize"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/version"
)

type mcpTool struct {
	Name        string
	Title       string
	Description string
	Scope       string
	ReadOnly    bool
	Destructive bool
	Schema      map[string]any
}

func schema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}
func prop(t, desc string) map[string]any { return map[string]any{"type": t, "description": desc} }
func propEnum(desc string, vals ...string) map[string]any {
	return map[string]any{"type": "string", "description": desc, "enum": vals}
}

var postInputProps = map[string]any{
	"title": prop("string", "Judul artikel"), "slug": prop("string", "Slug URL; kosong dibuat dari judul"),
	"excerpt": prop("string", "Ringkasan"), "content": prop("string", "Isi HTML bersih (disanitasi server)"),
	"type":              propEnum("post atau page", "post", "page"),
	"status":            propEnum("draft, pending, approved, scheduled, published (author hanya draft/pending; approved/scheduled/published wajib lolos checklist SEO tanpa cek fail)", "draft", "pending", "approved", "scheduled", "published"),
	"published_at":      prop("string", "RFC3339 atau YYYY-MM-DD HH:MM WIB; wajib untuk scheduled"),
	"author_slug":       prop("string", "Slug author (admin/editor saja; author diabaikan, selalu dirinya)"),
	"category_slug":     prop("string", "Slug kategori yang sudah ada"),
	"tags":              map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Nama tag; dibuat bila belum ada"},
	"featured_image_id": prop("integer", "ID media featured image"),
	"meta_title":        prop("string", "SEO title"), "meta_description": prop("string", "SEO meta description"),
	"focus_keyword": prop("string", "Focus keyphrase SEO"), "canonical_url": prop("string", "Canonical URL"),
	"language":          propEnum("id (utama) atau en (prefix /en/)", "id", "en"),
	"translation_of_id": prop("integer", "ID artikel pasangan bahasa lain"),
	"series_slug":       prop("string", "Slug seri artikel bahasa yang sama (kosong = lepas dari seri; seri dibuat lewat series_create)"),
	"series_order":      prop("integer", "Nomor bagian dalam seri; 0 = bagian berikutnya di akhir seri"),
}

func mcpTools() []mcpTool {
	idProp := map[string]any{"id": prop("integer", "ID numerik")}
	return []mcpTool{
		{"site_info", "Info situs", "Judul, URL, bahasa, tema, jumlah konten, versi, role+scope token (tanpa secret). Scope site:read.", "site:read", true, false, schema(map[string]any{})},
		{"posts_list", "Daftar artikel", "Daftar artikel terbaru (semua status; author hanya miliknya). Scope posts:read.", "posts:read", true, false, schema(map[string]any{
			"status": propEnum("Filter status", "draft", "pending", "approved", "scheduled", "published"), "language": propEnum("Filter bahasa", "id", "en"),
			"limit": prop("integer", "Maks 100, default 20")})},
		{"posts_search", "Cari artikel", "Pencarian full-text artikel terbit. Scope posts:read.", "posts:read", true, false, schema(map[string]any{
			"query": prop("string", "Kata kunci"), "language": propEnum("Bahasa", "id", "en"), "limit": prop("integer", "Maks 50")}, "query")},
		{"posts_get", "Baca artikel", "Baca satu artikel lengkap by id atau slug+language. Scope posts:read.", "posts:read", true, false, schema(map[string]any{
			"id": prop("integer", "ID artikel"), "slug": prop("string", "Slug artikel"), "language": propEnum("Bahasa slug", "id", "en")})},
		{"posts_create", "Buat artikel", "Buat artikel/halaman. Default draft; author hanya draft/pending miliknya. Scope posts:write.", "posts:write", false, false, schema(postInputProps, "title", "content")},
		{"posts_update", "Edit artikel", "Edit sebagian field artikel by id (field kosong tidak diubah; tags mengganti semua). Scope posts:write.", "posts:write", false, false, schema(mergeProps(idProp, postInputProps), "id")},
		{"posts_publish", "Terbitkan artikel", "Publish artikel sekarang (admin/editor). Scope posts:write.", "posts:write", false, false, schema(idProp, "id")},
		{"posts_schedule", "Jadwalkan artikel", "Jadwalkan artikel pada published_at (admin/editor). Scope posts:write.", "posts:write", false, false, schema(map[string]any{
			"id": prop("integer", "ID artikel"), "published_at": prop("string", "RFC3339 atau YYYY-MM-DD HH:MM WIB")}, "id", "published_at")},
		{"posts_unpublish", "Tarik artikel ke draft", "Ubah artikel jadi draft. Scope posts:write.", "posts:write", false, false, schema(idProp, "id")},
		{"posts_delete", "Hapus artikel", "DESTRUKTIF: hapus artikel permanen. Scope posts:delete.", "posts:delete", false, true, schema(idProp, "id")},
		{"categories_list", "Daftar kategori", "Semua kategori. Scope posts:read.", "posts:read", true, false, schema(map[string]any{})},
		{"categories_create", "Buat kategori", "Buat/ubah kategori (admin/editor). Scope taxonomy:write.", "taxonomy:write", false, false, schema(map[string]any{
			"name": prop("string", "Nama kategori"), "slug": prop("string", "Slug; kosong dari nama"), "description": prop("string", "Deskripsi")}, "name")},
		{"tags_list", "Daftar tag", "Semua tag. Scope posts:read.", "posts:read", true, false, schema(map[string]any{})},
		{"tags_create", "Buat tag", "Buat tag (admin/editor). Scope taxonomy:write.", "taxonomy:write", false, false, schema(map[string]any{
			"name": prop("string", "Nama tag"), "slug": prop("string", "Slug; kosong dari nama")}, "name")},
		{"series_list", "Daftar seri artikel", "Semua seri artikel/jalur belajar dwibahasa. Scope posts:read.", "posts:read", true, false, schema(map[string]any{
			"language": propEnum("Filter bahasa", "id", "en")})},
		{"series_create", "Buat seri artikel", "Buat seri artikel/jalur belajar (admin/editor). Tetapkan artikel lewat series_slug+series_order di posts_create/posts_update. Scope taxonomy:write.", "taxonomy:write", false, false, schema(map[string]any{
			"title": prop("string", "Judul seri"), "slug": prop("string", "Slug; kosong dari judul"),
			"language":    propEnum("id (utama, /seri/) atau en (/en/series/)", "id", "en"),
			"description": prop("string", "Deskripsi seri untuk arsip publik")}, "title")},
		{"media_list", "Daftar media", "Daftar gambar media library (author hanya upload sendiri). Scope media:read.", "media:read", true, false, schema(map[string]any{
			"limit": prop("integer", "Maks 100, default 50")})},
		{"media_upload", "Upload gambar", "Upload gambar base64 jpg/png/webp/gif maks 5 MB; WebP lossy/lossless cerdas + varian responsif 320/640/960/1280 + thumbnail dibuat otomatis. Scope media:write.", "media:write", false, false, schema(map[string]any{
			"filename": prop("string", "Nama file, mis. foto.jpg"), "content_base64": prop("string", "Isi file base64"),
			"alt_text": prop("string", "Alt text SEO/aksesibilitas")}, "filename", "content_base64")},
		{"media_update_alt", "Edit alt media", "Ubah alt text media. Scope media:write.", "media:write", false, false, schema(map[string]any{
			"id": prop("integer", "ID media"), "alt_text": prop("string", "Alt text baru")}, "id", "alt_text")},
		{"media_delete", "Hapus media", "DESTRUKTIF: hapus media + file lokalnya. Scope media:delete.", "media:delete", false, true, schema(idProp, "id")},
		{"comments_list", "Daftar komentar", "Komentar untuk moderasi (admin/editor); email tampil untuk moderasi. Scope comments:read.", "comments:read", true, false, schema(map[string]any{
			"status": propEnum("Filter status", "pending", "approved", "spam", "trash"), "limit": prop("integer", "Maks 100")})},
		{"comments_moderate", "Moderasi komentar", "Set status komentar approved/pending/spam/trash (admin/editor). Scope comments:write.", "comments:write", false, false, schema(map[string]any{
			"id": prop("integer", "ID komentar"), "status": propEnum("Status baru", "approved", "pending", "spam", "trash")}, "id", "status")},
		{"comments_reply", "Balas komentar", "Balas komentar sebagai admin/editor, langsung approved. Scope comments:write.", "comments:write", false, false, schema(map[string]any{
			"id": prop("integer", "ID komentar induk"), "body": prop("string", "Isi balasan teks")}, "id", "body")},
		{"comments_delete", "Hapus komentar", "DESTRUKTIF: hapus komentar permanen. Scope comments:delete.", "comments:delete", false, true, schema(idProp, "id")},
		{"analytics_summary", "Ringkasan analytics", "Views/uniques + halaman teratas + harian (admin/editor, tanpa data pribadi). Scope analytics:read.", "analytics:read", true, false, schema(map[string]any{
			"days": prop("integer", "Rentang hari 1-90, default 30")})},
		{"redirects_list", "Daftar redirect", "Semua redirect 301/302 + hit (admin). Scope redirects:read.", "redirects:read", true, false, schema(map[string]any{})},
		{"redirects_create", "Buat redirect", "Buat/ubah redirect; loop & konflik slug ditolak (admin). Scope redirects:write.", "redirects:write", false, false, schema(map[string]any{
			"old_path": prop("string", "Path lama, mis. /artikel-lama/"), "new_path": prop("string", "Path/URL tujuan"),
			"status_code": prop("integer", "301 (default) atau 302")}, "old_path", "new_path")},
		{"redirects_delete", "Hapus redirect", "DESTRUKTIF: hapus redirect (admin). Scope redirects:delete.", "redirects:delete", false, true, schema(idProp, "id")},
		{"newsletter_summary", "Ringkasan newsletter", "Jumlah subscriber per status + terbaru tersamar (admin). Scope newsletter:read.", "newsletter:read", true, false, schema(map[string]any{})},
	}
}

func mergeProps(a, b map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range b {
		out[k] = v
	}
	for k, v := range a {
		out[k] = v
	}
	return out
}

func mcpToolDefinitions() []map[string]any {
	out := []map[string]any{}
	for _, t := range mcpTools() {
		out = append(out, map[string]any{
			"name": t.Name, "title": t.Title, "description": t.Description,
			"inputSchema": t.Schema,
			"annotations": map[string]any{
				"title": t.Title, "readOnlyHint": t.ReadOnly,
				"destructiveHint": t.Destructive, "idempotentHint": t.ReadOnly,
				"openWorldHint": false,
			},
		})
	}
	return out
}

func findMCPTool(name string) (mcpTool, bool) {
	for _, t := range mcpTools() {
		if t.Name == name {
			return t, true
		}
	}
	return mcpTool{}, false
}

// --- argumen ---

type mcpArgs map[string]json.RawMessage

func (a mcpArgs) has(k string) bool { _, ok := a[k]; return ok }
func (a mcpArgs) str(k string) string {
	var v string
	_ = json.Unmarshal(a[k], &v)
	return strings.TrimSpace(v)
}
func (a mcpArgs) num(k string) int64 {
	var v float64
	_ = json.Unmarshal(a[k], &v)
	return int64(v)
}
func (a mcpArgs) strList(k string) []string {
	var v []string
	_ = json.Unmarshal(a[k], &v)
	return v
}

func toolOK(data any) map[string]any {
	b, _ := json.Marshal(data)
	return map[string]any{
		"content":           []map[string]any{{"type": "text", "text": string(b)}},
		"structuredContent": data,
		"isError":           false,
	}
}
func toolErr(format string, args ...any) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": fmt.Sprintf(format, args...)}},
		"isError": true,
	}
}

func clampLimit(v int64, def, max int) int {
	if v <= 0 {
		return def
	}
	if v > int64(max) {
		return max
	}
	return int(v)
}

// callMCPTool: cek scope + rate limit tulis, eksekusi, audit.
func (a *App) callMCPTool(ctx context.Context, p mcpPrincipal, name string, rawArgs json.RawMessage) map[string]any {
	tool, ok := findMCPTool(name)
	if !ok {
		return toolErr("tool tidak dikenal: %s", name)
	}
	if !p.hasScope(tool.Scope) {
		a.auditMCP(ctx, p, name, "mcp_tool", 0, name, "ditolak: scope kurang, butuh "+tool.Scope)
		return toolErr("scope token tidak cukup: tool %s butuh scope %s", name, tool.Scope)
	}
	if !tool.ReadOnly && !globalMCPLimiter.allow(fmt.Sprintf("mcp-write:%d", p.TokenID), mcpWriteRateLimit) {
		return toolErr("rate limit tulis MCP tercapai, coba lagi sebentar")
	}
	args := mcpArgs{}
	if len(rawArgs) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return toolErr("arguments harus objek JSON")
		}
	}
	result, objType, objID, label := a.execMCPTool(ctx, p, tool, args)
	status := "sukses"
	if result["isError"] == true {
		status = "gagal"
	}
	a.auditMCP(ctx, p, name, objType, objID, label, status)
	return result
}

func (a *App) execMCPTool(ctx context.Context, p mcpPrincipal, tool mcpTool, args mcpArgs) (map[string]any, string, int64, string) {
	switch tool.Name {
	case "site_info":
		return a.mcpSiteInfo(ctx, p), "site", 0, a.Cfg.SiteTitle
	case "posts_list", "posts_search", "posts_get", "posts_create", "posts_update",
		"posts_publish", "posts_schedule", "posts_unpublish", "posts_delete":
		return a.mcpPosts(ctx, p, tool.Name, args)
	case "categories_list", "categories_create", "tags_list", "tags_create", "series_list", "series_create":
		return a.mcpTaxonomy(ctx, p, tool.Name, args)
	case "media_list", "media_upload", "media_update_alt", "media_delete":
		return a.mcpMedia(ctx, p, tool.Name, args)
	case "comments_list", "comments_moderate", "comments_reply", "comments_delete":
		return a.mcpComments(ctx, p, tool.Name, args)
	case "analytics_summary":
		if !canManageContent(p.User) {
			return toolErr("analytics hanya admin/editor"), "analytics", 0, ""
		}
		days := clampLimit(args.num("days"), 30, 90)
		views, uniques, top, daily := a.Store.AnalyticsSummary(ctx, days)
		topOut := []map[string]any{}
		for _, r := range top {
			topOut = append(topOut, map[string]any{"path": r.Path, "views": r.Views, "uniques": r.Uniques})
		}
		dailyOut := []map[string]any{}
		for _, r := range daily {
			dailyOut = append(dailyOut, map[string]any{"day": r.Day, "views": r.Views, "uniques": r.Uniques})
		}
		return toolOK(map[string]any{"days": days, "views": views, "uniques": uniques, "top": topOut, "daily": dailyOut}), "analytics", 0, ""
	case "redirects_list", "redirects_create", "redirects_delete":
		return a.mcpRedirects(ctx, p, tool.Name, args)
	case "newsletter_summary":
		if !isAdminUser(p.User) {
			return toolErr("newsletter hanya admin"), "newsletter", 0, ""
		}
		subs, err := a.Store.ListSubscribers(ctx)
		if err != nil {
			return toolErr("gagal membaca subscriber"), "newsletter", 0, ""
		}
		counts := map[string]int{}
		recent := []map[string]any{}
		for i, s := range subs {
			counts[s.Status]++
			if i < 10 {
				recent = append(recent, map[string]any{"email": maskEmail(s.Email), "status": s.Status,
					"created_at": s.CreatedAt.Format(time.RFC3339)})
			}
		}
		return toolOK(map[string]any{"total_listed": len(subs), "counts": counts, "recent_masked": recent}), "newsletter", 0, ""
	}
	return toolErr("tool belum diimplementasikan: %s", tool.Name), "mcp_tool", 0, tool.Name
}

func maskEmail(email string) string {
	local, domain, ok := strings.Cut(email, "@")
	if !ok || local == "" {
		return "***"
	}
	return string([]rune(local)[0]) + "***@" + domain
}

func (a *App) mcpSiteInfo(ctx context.Context, p mcpPrincipal) map[string]any {
	get := func(k string) string { v, _ := a.Store.GetSetting(ctx, k); return v }
	posts, _ := a.Store.ListPostsAdmin(ctx)
	counts := map[string]int{}
	for _, post := range posts {
		counts[post.Status]++
	}
	cats, _ := a.Store.Categories(ctx)
	tags, _ := a.Store.Tags(ctx)
	title := get("site_title")
	if title == "" {
		title = a.Cfg.SiteTitle
	}
	desc := get("site_description")
	if desc == "" {
		desc = a.Cfg.SiteDescription
	}
	return toolOK(map[string]any{
		"site_title": title, "site_description": desc, "site_url": a.Cfg.SiteURL,
		"language": a.Cfg.Language, "timezone": a.Cfg.Timezone,
		"theme": models.NormalizeTheme(get("theme")), "version": version.Current(),
		"posts_by_status": counts, "categories": len(cats), "tags": len(tags),
		"comments_by_status": a.Store.CommentCounts(ctx),
		"token": map[string]any{"name": p.TokenName, "scopes": p.Scopes,
			"user": p.User.Username, "role": models.NormalizeRole(p.User.Role)},
	})
}

func (a *App) mcpPostJSON(p models.Post) map[string]any {
	out := postJSON(a, p)
	out["author_id"] = p.AuthorID
	out["reviewer_id"] = p.ReviewerID
	out["featured_image_id"] = p.FeaturedImageID
	out["featured_image_url"] = p.FeaturedImageURL
	out["focus_keyword"] = p.FocusKeyword
	out["canonical_url"] = p.CanonicalURL
	out["translation_group_id"] = p.TranslationGroupID
	out["created_at"] = p.CreatedAt.Format(time.RFC3339)
	out["updated_at"] = p.UpdatedAt.Format(time.RFC3339)
	return out
}

// applyPostArgs menerapkan field artikel dari argumen MCP ke post.
// partial=true (update): hanya field yang hadir yang diubah.
func (a *App) applyPostArgs(ctx context.Context, p mcpPrincipal, post *models.Post, args mcpArgs, partial bool) error {
	set := func(k string, dst *string) {
		if args.has(k) && (!partial || args.str(k) != "") {
			*dst = args.str(k)
		}
	}
	set("title", &post.Title)
	if args.has("slug") && args.str("slug") != "" {
		post.Slug = models.Slugify(args.str("slug"))
	}
	set("excerpt", &post.Excerpt)
	if args.has("content") && (!partial || args.str("content") != "") {
		post.ContentHTML = htmlsanitize.Clean(args.str("content"))
	}
	if args.has("type") && args.str("type") != "" {
		if t := args.str("type"); t == "post" || t == "page" {
			post.Type = t
		} else {
			return fmt.Errorf("type hanya post/page")
		}
	}
	if args.has("status") && args.str("status") != "" {
		if !validPostStatus(args.str("status")) {
			return fmt.Errorf("status hanya draft/pending/approved/scheduled/published")
		}
		post.Status = args.str("status")
	}
	if args.has("published_at") && args.str("published_at") != "" {
		t, err := parseAPITime(args.str("published_at"))
		if err != nil {
			return fmt.Errorf("published_at tidak valid")
		}
		post.PublishedAt = t
	}
	set("meta_title", &post.MetaTitle)
	set("meta_description", &post.MetaDescription)
	set("focus_keyword", &post.FocusKeyword)
	set("canonical_url", &post.CanonicalURL)
	if args.has("language") && args.str("language") != "" {
		post.Language = models.NormalizeLanguage(args.str("language"))
	}
	if args.has("translation_of_id") {
		post.TranslationOfID = args.num("translation_of_id")
	}
	if args.has("featured_image_id") {
		fid := args.num("featured_image_id")
		if fid > 0 {
			media, err := a.Store.GetMedia(ctx, fid)
			if err != nil {
				return fmt.Errorf("featured_image_id tidak dikenal")
			}
			if !canAccessMedia(p.User, media) {
				return fmt.Errorf("featured_image_id bukan media Anda")
			}
		}
		post.FeaturedImageID = fid
		if fid > 0 {
			if media, err := a.Store.GetMedia(ctx, fid); err == nil {
				post.FeaturedImageURL = media.FilePath
				post.FeaturedImageAlt = media.AltText
			}
		} else {
			post.FeaturedImageURL, post.FeaturedImageAlt = "", ""
		}
	}
	if args.has("category_slug") && args.str("category_slug") != "" {
		found := false
		cats, _ := a.Store.Categories(ctx)
		for _, c := range cats {
			if c.Slug == args.str("category_slug") {
				post.CategoryID, found = c.ID, true
			}
		}
		if !found {
			return fmt.Errorf("category_slug tidak dikenal")
		}
	}
	if args.has("series_slug") || args.has("series_order") {
		post.SeriesSet = true
		if args.has("series_order") {
			post.SeriesOrder = int(args.num("series_order"))
		}
		if args.has("series_slug") {
			slug := models.Slugify(args.str("series_slug"))
			if slug == "" {
				post.SeriesID, post.SeriesSlug, post.SeriesTitle = 0, "", ""
			} else {
				sr, err := a.Store.SeriesBySlugLang(ctx, slug, post.Lang())
				if err != nil {
					return fmt.Errorf("series_slug tidak dikenal untuk bahasa artikel ini")
				}
				post.SeriesID, post.SeriesSlug, post.SeriesTitle = sr.ID, sr.Slug, sr.Title
			}
		}
	}
	if args.has("tags") {
		post.Tags = nil
		for _, name := range args.strList("tags") {
			if strings.TrimSpace(name) == "" {
				continue
			}
			t, err := a.Store.EnsureTag(ctx, strings.TrimSpace(name))
			if err != nil {
				return err
			}
			post.Tags = append(post.Tags, t)
		}
	}
	// Author: selalu dirinya + hanya draft/pending (RBAC yang sama
	// dengan admin). post.Status di sini sudah memuat status
	// permintaan (atau status lama bila tidak diminta), jadi
	// normalizeStatusForRole cukup dipanggil dengan requested yang
	// sama: pending dipertahankan, approved/scheduled/published
	// dipaksa draft.
	if !canManageContent(p.User) {
		post.AuthorID = p.User.ID
		status, _ := normalizeStatusForRole(p.User, post.Status, post.Status)
		post.Status = status
		if post.Type == "page" {
			post.Type = "post"
		}
	} else if args.has("author_slug") && args.str("author_slug") != "" {
		u, err := a.Store.UserBySlug(ctx, args.str("author_slug"))
		if err != nil {
			return fmt.Errorf("author_slug tidak dikenal")
		}
		post.AuthorID = u.ID
	}
	if post.Status == "scheduled" && post.PublishedAt.IsZero() {
		return fmt.Errorf("scheduled wajib published_at")
	}
	return nil
}

func (a *App) saveMCPPost(ctx context.Context, p mcpPrincipal, post models.Post, prevStatus string) (int64, error) {
	// Checklist pra-terbit SEO (kartu #61) untuk approved/
	// scheduled/published dari status belum terbit, sama seperti
	// form admin/API. Featured image lama yang belum termuat
	// URL/alt-nya dilengkapi dulu agar cek alt akurat.
	if post.FeaturedImageID > 0 && post.FeaturedImageURL == "" {
		if media, err := a.Store.GetMedia(ctx, post.FeaturedImageID); err == nil {
			post.FeaturedImageURL = media.FilePath
			if post.FeaturedImageAlt == "" {
				post.FeaturedImageAlt = media.AltText
			}
		}
	}
	if err := a.checkPrePublishSEO(prevStatus, post); err != nil {
		return 0, err
	}
	post.RevisionAuthorID = p.User.ID
	id, err := a.Store.SavePost(ctx, post)
	if err != nil {
		return 0, err
	}
	post.ID = id
	a.auditWorkflow(ctx, p.User, p.IP, post, prevStatus)
	a.InvalidatePageCache()
	a.EmitWebhook(ctx, "post.updated", post)
	if post.Status == "published" && prevStatus != "published" {
		a.EmitWebhook(ctx, "post.published", post)
	}
	return id, nil
}

func (a *App) mcpPosts(ctx context.Context, p mcpPrincipal, name string, args mcpArgs) (map[string]any, string, int64, string) {
	switch name {
	case "posts_list":
		posts, err := a.Store.ListPostsAdminLang(ctx, args.str("language"))
		if err != nil {
			return toolErr("gagal membaca artikel"), "post", 0, ""
		}
		limit := clampLimit(args.num("limit"), 20, 100)
		out := []map[string]any{}
		for _, post := range posts {
			if !canAccessPost(p.User, post) {
				continue
			}
			if s := args.str("status"); s != "" && post.Status != s {
				continue
			}
			summary := a.mcpPostJSON(post)
			delete(summary, "content")
			out = append(out, summary)
			if len(out) >= limit {
				break
			}
		}
		return toolOK(map[string]any{"data": out, "count": len(out)}), "post", 0, ""
	case "posts_search":
		if args.str("query") == "" {
			return toolErr("query wajib"), "post", 0, ""
		}
		res, err := a.Store.SearchPostsPageLang(ctx, args.str("query"), 1,
			clampLimit(args.num("limit"), 10, 50), models.NormalizeLanguage(args.str("language")))
		if err != nil {
			return toolErr("pencarian gagal"), "post", 0, ""
		}
		out := []map[string]any{}
		for _, post := range res.Posts {
			summary := a.mcpPostJSON(post)
			delete(summary, "content")
			out = append(out, summary)
		}
		return toolOK(map[string]any{"data": out, "total": res.Total}), "post", 0, ""
	case "posts_get":
		var post models.Post
		var err error
		if args.num("id") > 0 {
			post, err = a.Store.GetPostAdmin(ctx, args.num("id"))
		} else if args.str("slug") != "" {
			post, err = a.Store.PostBySlugLang(ctx, args.str("slug"), models.NormalizeLanguage(args.str("language")))
			if err == nil {
				post, err = a.Store.GetPostAdmin(ctx, post.ID)
			}
		} else {
			return toolErr("id atau slug wajib"), "post", 0, ""
		}
		if err != nil {
			return toolErr("artikel tidak ditemukan"), "post", 0, ""
		}
		if !canAccessPost(p.User, post) {
			return toolErr("artikel bukan milik Anda"), "post", post.ID, post.Title
		}
		return toolOK(map[string]any{"data": a.mcpPostJSON(post)}), "post", post.ID, post.Title
	case "posts_create":
		if args.str("title") == "" || args.str("content") == "" {
			return toolErr("title dan content wajib"), "post", 0, ""
		}
		post := models.Post{AuthorID: p.User.ID, Type: "post", Status: "draft", Language: "id"}
		if post.AuthorID == 0 { // token legacy admin: admin pertama
			if users, err := a.Store.Users(ctx); err == nil {
				for _, u := range users {
					if u.Role == models.RoleAdmin {
						post.AuthorID = u.ID
						break
					}
				}
			}
		}
		if err := a.applyPostArgs(ctx, p, &post, args, false); err != nil {
			return toolErr("%s", err.Error()), "post", 0, post.Title
		}
		if post.Slug == "" {
			post.Slug = models.Slugify(post.Title)
		}
		id, err := a.saveMCPPost(ctx, p, post, "")
		if err != nil {
			return toolErr("gagal membuat artikel: %s", err.Error()), "post", 0, post.Title
		}
		saved, _ := a.Store.GetPostAdmin(ctx, id)
		return toolOK(map[string]any{"data": a.mcpPostJSON(saved)}), "post", id, saved.Title
	case "posts_delete":
		post, err := a.Store.GetPostAdmin(ctx, args.num("id"))
		if err != nil {
			return toolErr("artikel tidak ditemukan"), "post", args.num("id"), ""
		}
		if !canAccessPost(p.User, post) {
			return toolErr("artikel bukan milik Anda"), "post", post.ID, post.Title
		}
		if err := a.Store.DeletePost(ctx, post.ID); err != nil {
			return toolErr("gagal menghapus artikel"), "post", post.ID, post.Title
		}
		a.InvalidatePageCache()
		a.EmitWebhook(ctx, "post.deleted", post)
		return toolOK(map[string]any{"ok": true, "deleted_id": post.ID, "slug": post.Slug}), "post", post.ID, post.Title
	default: // update/publish/schedule/unpublish
		post, err := a.Store.GetPostAdmin(ctx, args.num("id"))
		if err != nil {
			return toolErr("artikel tidak ditemukan"), "post", args.num("id"), ""
		}
		if !canAccessPost(p.User, post) {
			return toolErr("artikel bukan milik Anda"), "post", post.ID, post.Title
		}
		prev := post.Status
		switch name {
		case "posts_update":
			if err := a.applyPostArgs(ctx, p, &post, args, true); err != nil {
				return toolErr("%s", err.Error()), "post", post.ID, post.Title
			}
		case "posts_publish", "posts_schedule":
			if !canManageContent(p.User) {
				return toolErr("author tidak bisa publish/jadwal; minta editor/admin"), "post", post.ID, post.Title
			}
			if name == "posts_publish" {
				post.Status = "published"
				post.PublishedAt = time.Now().In(models.Jakarta)
			} else {
				t, err := parseAPITime(args.str("published_at"))
				if err != nil {
					return toolErr("published_at tidak valid"), "post", post.ID, post.Title
				}
				post.Status, post.PublishedAt = "scheduled", t
			}
		case "posts_unpublish":
			post.Status = "draft"
		}
		if _, err := a.saveMCPPost(ctx, p, post, prev); err != nil {
			return toolErr("gagal menyimpan artikel: %s", err.Error()), "post", post.ID, post.Title
		}
		saved, _ := a.Store.GetPostAdmin(ctx, post.ID)
		return toolOK(map[string]any{"data": a.mcpPostJSON(saved)}), "post", post.ID, saved.Title
	}
}

func (a *App) mcpTaxonomy(ctx context.Context, p mcpPrincipal, name string, args mcpArgs) (map[string]any, string, int64, string) {
	switch name {
	case "categories_list":
		cats, err := a.Store.Categories(ctx)
		if err != nil {
			return toolErr("gagal membaca kategori"), "category", 0, ""
		}
		out := []map[string]any{}
		for _, c := range cats {
			out = append(out, map[string]any{"id": c.ID, "slug": c.Slug, "name": c.Name, "description": c.Description})
		}
		return toolOK(map[string]any{"data": out}), "category", 0, ""
	case "tags_list":
		tags, err := a.Store.Tags(ctx)
		if err != nil {
			return toolErr("gagal membaca tag"), "tag", 0, ""
		}
		out := []map[string]any{}
		for _, t := range tags {
			out = append(out, map[string]any{"id": t.ID, "slug": t.Slug, "name": t.Name})
		}
		return toolOK(map[string]any{"data": out}), "tag", 0, ""
	case "categories_create":
		if !canManageContent(p.User) {
			return toolErr("kategori hanya admin/editor"), "category", 0, ""
		}
		cat := models.Category{Name: args.str("name"), Slug: models.Slugify(args.str("slug")), Description: args.str("description")}
		if cat.Name == "" {
			return toolErr("name wajib"), "category", 0, ""
		}
		if cat.Slug == "" {
			cat.Slug = models.Slugify(cat.Name)
		}
		if err := a.Store.SaveCategory(ctx, cat); err != nil {
			return toolErr("gagal menyimpan kategori: %s", err.Error()), "category", 0, cat.Name
		}
		a.InvalidatePageCache()
		cats, _ := a.Store.Categories(ctx)
		for _, c := range cats {
			if c.Slug == cat.Slug {
				return toolOK(map[string]any{"data": map[string]any{"id": c.ID, "slug": c.Slug, "name": c.Name, "description": c.Description}}), "category", c.ID, c.Name
			}
		}
		return toolOK(map[string]any{"ok": true, "slug": cat.Slug}), "category", 0, cat.Name
	case "tags_create":
		if !canManageContent(p.User) {
			return toolErr("tag hanya admin/editor"), "tag", 0, ""
		}
		if args.str("name") == "" {
			return toolErr("name wajib"), "tag", 0, ""
		}
		tag, err := a.Store.EnsureTagWithSlug(ctx, args.str("name"), models.Slugify(args.str("slug")))
		if err != nil {
			return toolErr("gagal menyimpan tag: %s", err.Error()), "tag", 0, args.str("name")
		}
		return toolOK(map[string]any{"data": map[string]any{"id": tag.ID, "slug": tag.Slug, "name": tag.Name}}), "tag", tag.ID, tag.Name
	case "series_list":
		lang := args.str("language")
		if lang != "id" && lang != "en" {
			lang = ""
		}
		list, err := a.Store.ListSeries(ctx, lang)
		if err != nil {
			return toolErr("gagal membaca seri"), "series", 0, ""
		}
		out := []map[string]any{}
		for _, sr := range list {
			out = append(out, map[string]any{"id": sr.ID, "slug": sr.Slug, "language": sr.Lang(),
				"title": sr.Title, "description": sr.Description, "post_count": sr.PostCount,
				"url": a.absURL(sr.URLPath())})
		}
		return toolOK(map[string]any{"data": out}), "series", 0, ""
	case "series_create":
		if !canManageContent(p.User) {
			return toolErr("seri hanya admin/editor"), "series", 0, ""
		}
		sr := models.Series{
			Title: strings.TrimSpace(args.str("title")), Slug: models.Slugify(args.str("slug")),
			Language: models.NormalizeLanguage(args.str("language")), Description: args.str("description"),
		}
		if sr.Title == "" {
			return toolErr("title wajib"), "series", 0, ""
		}
		id, err := a.Store.SaveSeries(ctx, sr)
		if err != nil {
			return toolErr("gagal menyimpan seri: %s", err.Error()), "series", 0, sr.Title
		}
		a.InvalidatePageCache()
		saved, _ := a.Store.GetSeriesAdmin(ctx, id)
		return toolOK(map[string]any{"data": map[string]any{"id": saved.ID, "slug": saved.Slug,
			"language": saved.Lang(), "title": saved.Title, "description": saved.Description,
			"url": a.absURL(saved.URLPath())}}), "series", saved.ID, saved.Title
	}
	return toolErr("tool tidak dikenal"), "taxonomy", 0, ""
}

func mediaJSON(a *App, m models.Media) map[string]any {
	variants := make([]map[string]any, 0, len(m.Variants))
	for _, v := range m.Variants {
		variants = append(variants, map[string]any{
			"width": v.Width, "height": v.Height, "url": a.absURL(v.Path),
			"file_size": v.Size, "format": v.Format,
		})
	}
	return map[string]any{
		"id": m.ID, "file_name": m.FileName, "url": a.absURL(m.FilePath),
		"webp_url": a.absURL(m.WebPPath), "thumb_url": a.absURL(m.ThumbPath),
		"variants": variants, "srcset": m.Srcset(),
		"mime_type": m.MimeType, "file_size": m.FileSize, "width": m.Width, "height": m.Height,
		"alt_text": m.AltText, "uploaded_by": m.UploadedBy, "created_at": m.CreatedAt.Format(time.RFC3339),
	}
}

func (a *App) mcpMedia(ctx context.Context, p mcpPrincipal, name string, args mcpArgs) (map[string]any, string, int64, string) {
	switch name {
	case "media_list":
		media, err := a.Store.ListMedia(ctx, 200)
		if err != nil {
			return toolErr("gagal membaca media"), "media", 0, ""
		}
		limit := clampLimit(args.num("limit"), 50, 100)
		out := []map[string]any{}
		for _, m := range media {
			if !canAccessMedia(p.User, m) {
				continue
			}
			out = append(out, mediaJSON(a, m))
			if len(out) >= limit {
				break
			}
		}
		return toolOK(map[string]any{"data": out, "count": len(out)}), "media", 0, ""
	case "media_upload":
		raw := strings.TrimSpace(args.str("content_base64"))
		if i := strings.Index(raw, ","); strings.HasPrefix(raw, "data:") && i > 0 {
			raw = raw[i+1:]
		}
		data, err := base64.StdEncoding.DecodeString(raw)
		if err != nil || len(data) == 0 {
			return toolErr("content_base64 tidak valid"), "media", 0, ""
		}
		if len(data) > 5<<20 {
			return toolErr("gambar terlalu besar, maks 5 MB"), "media", 0, ""
		}
		filename := args.str("filename")
		if filename == "" {
			filename = "upload.jpg"
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "/mcp", nil)
		req.RemoteAddr = p.IP
		id, _, err := a.saveUploadAs(req, p.User, bytes.NewReader(data), filename, int64(len(data)), args.str("alt_text"))
		if err != nil {
			return toolErr("upload gagal: %s", err.Error()), "media", 0, filename
		}
		a.InvalidatePageCache()
		media, _ := a.Store.GetMedia(ctx, id)
		return toolOK(map[string]any{"data": mediaJSON(a, media)}), "media", id, media.FileName
	case "media_update_alt", "media_delete":
		media, err := a.Store.GetMedia(ctx, args.num("id"))
		if err != nil {
			return toolErr("media tidak ditemukan"), "media", args.num("id"), ""
		}
		if !canAccessMedia(p.User, media) {
			return toolErr("media bukan milik Anda"), "media", media.ID, media.FileName
		}
		if name == "media_update_alt" {
			if err := a.Store.UpdateMediaAlt(ctx, media.ID, args.str("alt_text")); err != nil {
				return toolErr("gagal edit alt"), "media", media.ID, media.FileName
			}
			a.InvalidatePageCache()
			media.AltText = args.str("alt_text")
			return toolOK(map[string]any{"data": mediaJSON(a, media)}), "media", media.ID, media.FileName
		}
		if err := a.Store.DeleteMedia(ctx, media.ID); err != nil {
			return toolErr("gagal menghapus media"), "media", media.ID, media.FileName
		}
		for _, path := range append([]string{media.FilePath, media.WebPPath, media.ThumbPath},
			variantPathsOf(media)...) {
			a.removeUploadFile(path)
		}
		a.InvalidatePageCache()
		return toolOK(map[string]any{"ok": true, "deleted_id": media.ID}), "media", media.ID, media.FileName
	}
	return toolErr("tool tidak dikenal"), "media", 0, ""
}

func commentJSON(c models.Comment) map[string]any {
	return map[string]any{
		"id": c.ID, "post_id": c.PostID, "parent_id": c.ParentID,
		"post_title": c.PostTitle, "post_slug": c.PostSlug,
		"author_name": c.AuthorName, "author_email": c.AuthorEmail,
		"body": c.Body, "status": c.Status, "spam_score": c.SpamScore,
		"created_at": c.CreatedAt.Format(time.RFC3339),
	}
}

func (a *App) mcpComments(ctx context.Context, p mcpPrincipal, name string, args mcpArgs) (map[string]any, string, int64, string) {
	if !canManageContent(p.User) {
		return toolErr("komentar hanya admin/editor"), "comment", 0, ""
	}
	switch name {
	case "comments_list":
		comments, err := a.Store.ListCommentsAdmin(ctx, args.str("status"))
		if err != nil {
			return toolErr("gagal membaca komentar"), "comment", 0, ""
		}
		limit := clampLimit(args.num("limit"), 50, 100)
		out := []map[string]any{}
		for _, c := range comments {
			out = append(out, commentJSON(c))
			if len(out) >= limit {
				break
			}
		}
		return toolOK(map[string]any{"data": out, "counts": a.Store.CommentCounts(ctx)}), "comment", 0, ""
	case "comments_moderate":
		c, err := a.Store.GetComment(ctx, args.num("id"))
		if err != nil {
			return toolErr("komentar tidak ditemukan"), "comment", args.num("id"), ""
		}
		switch args.str("status") {
		case "approved", "pending", "spam", "trash":
		default:
			return toolErr("status hanya approved/pending/spam/trash"), "comment", c.ID, ""
		}
		if err := a.Store.SetCommentStatus(ctx, c.ID, args.str("status")); err != nil {
			return toolErr("moderasi gagal"), "comment", c.ID, ""
		}
		a.InvalidatePageCache()
		c.Status = args.str("status")
		return toolOK(map[string]any{"data": commentJSON(c)}), "comment", c.ID, c.PostTitle
	case "comments_reply":
		parent, err := a.Store.GetComment(ctx, args.num("id"))
		if err != nil {
			return toolErr("komentar induk tidak ditemukan"), "comment", args.num("id"), ""
		}
		body := strings.TrimSpace(args.str("body"))
		if body == "" {
			return toolErr("body wajib"), "comment", parent.ID, ""
		}
		if len([]rune(body)) > 4000 {
			return toolErr("balasan terlalu panjang"), "comment", parent.ID, ""
		}
		reply := models.Comment{
			PostID: parent.PostID, ParentID: parent.ID,
			AuthorName: p.User.DisplayName, AuthorEmail: p.User.Email,
			Body: body, Status: "approved",
		}
		if reply.AuthorName == "" {
			reply.AuthorName = p.User.Username
		}
		id, err := a.Store.CreateComment(ctx, reply)
		if err != nil {
			return toolErr("balasan gagal disimpan"), "comment", parent.ID, ""
		}
		a.InvalidatePageCache()
		saved, _ := a.Store.GetComment(ctx, id)
		return toolOK(map[string]any{"data": commentJSON(saved)}), "comment", id, parent.PostTitle
	case "comments_delete":
		c, err := a.Store.GetComment(ctx, args.num("id"))
		if err != nil {
			return toolErr("komentar tidak ditemukan"), "comment", args.num("id"), ""
		}
		if err := a.Store.DeleteComment(ctx, c.ID); err != nil {
			return toolErr("hapus komentar gagal"), "comment", c.ID, ""
		}
		a.InvalidatePageCache()
		return toolOK(map[string]any{"ok": true, "deleted_id": c.ID}), "comment", c.ID, c.PostTitle
	}
	return toolErr("tool tidak dikenal"), "comment", 0, ""
}

func (a *App) mcpRedirects(ctx context.Context, p mcpPrincipal, name string, args mcpArgs) (map[string]any, string, int64, string) {
	if !isAdminUser(p.User) {
		return toolErr("redirect hanya admin"), "redirect", 0, ""
	}
	switch name {
	case "redirects_list":
		rows, err := a.Store.ListRedirects(ctx)
		if err != nil {
			return toolErr("gagal membaca redirect"), "redirect", 0, ""
		}
		out := []map[string]any{}
		for _, r := range rows {
			out = append(out, map[string]any{"id": r.ID, "old_path": r.OldPath, "new_path": r.NewPath,
				"status_code": r.StatusCode, "hit_count": r.HitCount})
		}
		return toolOK(map[string]any{"data": out}), "redirect", 0, ""
	case "redirects_create":
		code := int(args.num("status_code"))
		if code == 0 {
			code = 301
		}
		id, err := a.Store.SaveRedirect(ctx, models.Redirect{
			OldPath: args.str("old_path"), NewPath: args.str("new_path"), StatusCode: code})
		if err != nil {
			return toolErr("redirect ditolak: %s", err.Error()), "redirect", 0, args.str("old_path")
		}
		a.InvalidatePageCache()
		return toolOK(map[string]any{"ok": true, "id": id, "old_path": args.str("old_path"),
			"new_path": args.str("new_path"), "status_code": code}), "redirect", id, args.str("old_path")
	case "redirects_delete":
		if err := a.Store.DeleteRedirect(ctx, args.num("id")); err != nil {
			return toolErr("hapus redirect gagal"), "redirect", args.num("id"), ""
		}
		a.InvalidatePageCache()
		return toolOK(map[string]any{"ok": true, "deleted_id": args.num("id")}), "redirect", args.num("id"), ""
	}
	return toolErr("tool tidak dikenal"), "redirect", 0, ""
}

// --- resources ---

func (a *App) mcpResources(ctx context.Context, p mcpPrincipal) ([]map[string]any, error) {
	out := []map[string]any{
		{"uri": "jugoblog://site", "name": "Info situs JuGoBlog", "mimeType": "application/json",
			"description": "Judul, URL, tema, jumlah konten (scope site:read)"},
		{"uri": "jugoblog://posts/latest", "name": "Artikel terbaru", "mimeType": "application/json",
			"description": "20 artikel terbit terbaru (scope posts:read)"},
		{"uri": "jugoblog://guide/writing", "name": "Panduan menulis JuGoBlog", "mimeType": "text/markdown",
			"description": "Aturan menulis + alur draft->publish untuk agent AI"},
	}
	if p.hasScope("comments:read") && canManageContent(p.User) {
		out = append(out, map[string]any{"uri": "jugoblog://comments/pending", "name": "Komentar menunggu moderasi",
			"mimeType": "application/json", "description": "Komentar pending (scope comments:read)"})
	}
	return out, nil
}

func (a *App) mcpReadResource(ctx context.Context, p mcpPrincipal, uri string) ([]map[string]any, error) {
	text := func(mime, body string) []map[string]any {
		return []map[string]any{{"uri": uri, "mimeType": mime, "text": body}}
	}
	switch {
	case uri == "jugoblog://guide/writing":
		return text("text/markdown", mcpWritingGuide), nil
	case uri == "jugoblog://site":
		if !p.hasScope("site:read") {
			return nil, fmt.Errorf("butuh scope site:read")
		}
		b, _ := json.Marshal(a.mcpSiteInfo(ctx, p)["structuredContent"])
		return text("application/json", string(b)), nil
	case uri == "jugoblog://posts/latest":
		if !p.hasScope("posts:read") {
			return nil, fmt.Errorf("butuh scope posts:read")
		}
		posts, err := a.Store.PublishedPostsCtx(ctx, 20)
		if err != nil {
			return nil, err
		}
		out := []map[string]any{}
		for _, post := range posts {
			s := a.mcpPostJSON(post)
			delete(s, "content")
			out = append(out, s)
		}
		b, _ := json.Marshal(map[string]any{"data": out})
		return text("application/json", string(b)), nil
	case strings.HasPrefix(uri, "jugoblog://posts/"):
		if !p.hasScope("posts:read") {
			return nil, fmt.Errorf("butuh scope posts:read")
		}
		id, err := strconv.ParseInt(strings.TrimPrefix(uri, "jugoblog://posts/"), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("uri artikel tidak valid")
		}
		post, err := a.Store.GetPostAdmin(ctx, id)
		if err != nil || !canAccessPost(p.User, post) {
			return nil, fmt.Errorf("artikel tidak ditemukan")
		}
		b, _ := json.Marshal(a.mcpPostJSON(post))
		return text("application/json", string(b)), nil
	case strings.HasPrefix(uri, "jugoblog://comments/"):
		if !p.hasScope("comments:read") || !canManageContent(p.User) {
			return nil, fmt.Errorf("butuh scope comments:read dan role admin/editor")
		}
		status := strings.TrimPrefix(uri, "jugoblog://comments/")
		comments, err := a.Store.ListCommentsAdmin(ctx, status)
		if err != nil {
			return nil, err
		}
		out := []map[string]any{}
		for _, c := range comments {
			out = append(out, commentJSON(c))
		}
		b, _ := json.Marshal(map[string]any{"data": out})
		return text("application/json", string(b)), nil
	}
	return nil, fmt.Errorf("resource tidak dikenal: %s", uri)
}

const mcpWritingGuide = "# Panduan menulis JuGoBlog untuk agent AI\n\n" +
	"1. Panggil site_info + categories_list/tags_list dulu agar kategori/tag valid.\n" +
	"2. Buat artikel sebagai draft (posts_create status=draft), isi HTML bersih: h2/h3, p, ul/ol, a, img, blockquote, table. Script/iframe/event handler dibuang sanitizer.\n" +
	"3. Judul 30-60 karakter, meta_description 120-160 karakter, excerpt ringkas, slug pendek, 2+ tautan internal bila relevan.\n" +
	"4. Periksa draft dengan posts_get, lalu posts_publish atau posts_schedule (admin/editor). Author hanya draft.\n" +
	"5. Bahasa: id di path biasa, en di /en/; tautkan pasangan dengan translation_of_id.\n" +
	"6. Komentar: comments_list status=pending, lalu comments_moderate/comments_reply.\n" +
	"7. Jangan mengarang harga/fakta; sebut sumber resmi untuk angka penting.\n"

// --- prompts ---

func mcpPromptDefinitions() []map[string]any {
	return []map[string]any{
		{"name": "tulis_artikel", "title": "Tulis artikel JuGoBlog",
			"description": "Alur menulis artikel draft lalu publish dengan standar SEO JuGoBlog",
			"arguments": []map[string]any{
				{"name": "topik", "description": "Topik artikel", "required": true},
				{"name": "kategori", "description": "Slug kategori", "required": false},
				{"name": "bahasa", "description": "id atau en", "required": false},
			}},
		{"name": "moderasi_komentar", "title": "Moderasi komentar",
			"description": "Tinjau komentar pending: approve yang layak, spam yang promosi/berbahaya, balas yang perlu jawaban",
			"arguments":   []map[string]any{}},
		{"name": "ringkasan_blog", "title": "Ringkasan kondisi blog",
			"description": "Ringkum info situs, artikel terbaru, analytics, dan komentar pending",
			"arguments": []map[string]any{
				{"name": "hari", "description": "Rentang analytics hari", "required": false},
			}},
	}
}

func (a *App) mcpGetPrompt(ctx context.Context, p mcpPrincipal, name string, args map[string]string) (map[string]any, error) {
	msg := func(text string) map[string]any {
		return map[string]any{"description": name, "messages": []map[string]any{
			{"role": "user", "content": map[string]any{"type": "text", "text": text}},
		}}
	}
	switch name {
	case "tulis_artikel":
		topik := strings.TrimSpace(args["topik"])
		if topik == "" {
			return nil, fmt.Errorf("argumen topik wajib")
		}
		lang := models.NormalizeLanguage(args["bahasa"])
		return msg(fmt.Sprintf("Tulis artikel JuGoBlog tentang %q (bahasa %s, kategori %q).\n\n%s\n"+
			"Gunakan tools MCP: site_info, categories_list, posts_create (draft), posts_get untuk memeriksa, "+
			"lalu tanyakan/putuskan publish dengan posts_publish. Laporkan id, slug, dan URL hasil.",
			topik, lang, args["kategori"], mcpWritingGuide)), nil
	case "moderasi_komentar":
		return msg("Moderasi komentar JuGoBlog lewat MCP: panggil comments_list status=pending. " +
			"Approve komentar relevan/sopan, tandai spam promosi judi/pinjaman/link berlebihan, " +
			"balas pertanyaan yang bisa dijawab faktual dengan comments_reply. Laporkan ringkasan tindakan per komentar."), nil
	case "ringkasan_blog":
		days := args["hari"]
		if days == "" {
			days = "30"
		}
		return msg(fmt.Sprintf("Buat ringkasan kondisi blog JuGoBlog: panggil site_info, posts_list limit=10, "+
			"analytics_summary days=%s, dan comments_list status=pending bila scope cukup. "+
			"Sajikan angka penting, artikel terbaru, halaman teratas, dan tindak lanjut yang disarankan.", days)), nil
	}
	return nil, fmt.Errorf("prompt tidak dikenal: %s", name)
}

// urutan scope untuk UI admin (checkbox token).
var MCPScopeOptions = []string{
	"site:read", "posts:read", "posts:write", "posts:delete",
	"taxonomy:write", "media:read", "media:write", "media:delete",
	"comments:read", "comments:write", "comments:delete",
	"analytics:read", "redirects:read", "redirects:write", "redirects:delete",
	"newsletter:read",
}

// ValidMCPScope true bila scope dikenal (atau wildcard lama).
func ValidMCPScope(scope string) bool {
	if scope == "*" || scope == "admin" {
		return true
	}
	for _, s := range MCPScopeOptions {
		if s == scope {
			return true
		}
	}
	return strings.HasSuffix(scope, ":*")
}

// NormalizeScopes membersihkan daftar scope dari form admin.
func NormalizeScopes(in []string) string {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] || !ValidMCPScope(s) {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

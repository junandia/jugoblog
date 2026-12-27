package controllers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/controllers"
	"github.com/junandia/jugoblog/internal/database"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/routes"
	"github.com/junandia/jugoblog/internal/views"
)

// Integrasi MCP HTTP: draft via MCP -> publish, moderasi komentar,
// token read-only + author ditolak sesuai scope/RBAC.
// Gate JUGOBLOG_TEST_MCP=1, DB_NAME wajib mengandung "test".
func TestMCPHTTPIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_MCP") != "1" {
		t.Skip("JUGOBLOG_TEST_MCP != 1")
	}
	cfg := config.Load()
	if !strings.Contains(cfg.DBName, "test") {
		t.Fatalf("DB_NAME %q tidak mengandung 'test'", cfg.DBName)
	}
	ctx := context.Background()
	db, err := database.Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) int64 {
		res, err := db.ExecContext(ctx, q, args...)
		if err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	exec(`DELETE FROM posts WHERE slug LIKE 'artikel-mcp-uji%' OR slug IN ('draft-author-mcp','pending-author-mcp')`)
	exec(`DELETE FROM media WHERE file_name LIKE 'mcp-%'`)
	exec(`DELETE FROM users WHERE username LIKE 'mcp%'`)
	hash, _ := bcrypt.GenerateFromPassword([]byte("password-uji-123"), bcrypt.MinCost)
	adminID := exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role,is_active) VALUES ('mcpadmin','mcpadmin@test.local',?,'MCP Admin','mcpadmin','admin',1)`, string(hash))
	authorID := exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role,is_active) VALUES ('mcpauthor','mcpauthor@test.local',?,'MCP Author','mcpauthor','author',1)`, string(hash))
	store := models.NewStore(db)
	_ = store.EnsureSeed(ctx)
	adminToken := "jgb_mcp_admin_uji"
	authorToken := "jgb_mcp_author_uji"
	readonlyToken := "jgb_mcp_readonly_uji"
	if _, err := store.CreateAPITokenForUser(ctx, "mcp-admin-uji", controllers.TokenHash(adminToken),
		controllers.NormalizeScopes(controllers.MCPScopeOptions), adminID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateAPITokenForUser(ctx, "mcp-author-uji", controllers.TokenHash(authorToken),
		"site:read,posts:read,posts:write,media:read,media:write", authorID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateAPITokenForUser(ctx, "mcp-readonly-uji", controllers.TokenHash(readonlyToken),
		"site:read,posts:read", adminID); err != nil {
		t.Fatal(err)
	}
	vw, err := views.New()
	if err != nil {
		t.Fatal(err)
	}
	app := controllers.NewApp(vw, store, cfg)
	srv := httptest.NewServer(routes.New(app))
	defer srv.Close()

	call := func(token, method string, params any) (int, map[string]any) {
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		out := map[string]any{}
		_ = json.Unmarshal(raw, &out)
		return resp.StatusCode, out
	}
	tool := func(token, name string, args map[string]any) map[string]any {
		code, resp := call(token, "tools/call", map[string]any{"name": name, "arguments": args})
		if code != http.StatusOK {
			t.Fatalf("tool %s HTTP %d: %v", name, code, resp)
		}
		return resp["result"].(map[string]any)
	}
	structured := func(result map[string]any) map[string]any {
		if result["isError"] == true {
			t.Fatalf("tool error: %v", result["content"])
		}
		return result["structuredContent"].(map[string]any)
	}

	if code, _ := call("", "tools/list", nil); code != http.StatusUnauthorized {
		t.Fatalf("tanpa token = %d, mau 401", code)
	}
	if code, resp := call(adminToken, "initialize", map[string]any{"protocolVersion": "2025-06-18"}); code != 200 ||
		resp["result"].(map[string]any)["protocolVersion"] != "2025-06-18" {
		t.Fatalf("initialize = %d %v", code, resp)
	}
	// Token read-only tidak bisa menulis.
	if result := tool(readonlyToken, "posts_create", map[string]any{"title": "X", "content": "<p>x</p>"}); result["isError"] != true {
		t.Fatal("token read-only bisa posts_create")
	}
	// Draft via MCP (XSS harus tersanitasi), lalu publish. Sejak
	// gerbang pra-terbit #61 artikelnya harus lolos SEO checker
	// (frasa kunci, meta, ±800 kata, featured image, internal link).
	mediaID := exec(`INSERT INTO media (file_name,file_path,mime_type,file_size,alt_text,uploaded_by)
		VALUES ('mcp-featured.jpg','/uploads/mcp-featured.jpg','image/jpeg',10,'Thumbnail artikel MCP uji',?)`, adminID)
	created := structured(tool(adminToken, "posts_create", map[string]any{
		"title": "Artikel MCP Uji yang Aman untuk Agent AI", "status": "draft", "category_slug": "umum",
		"content": ed61SEOContent("Artikel MCP uji ini dibuat lewat protokol agent AI.") +
			`<script>alert(1)</script><p onclick="x()">Aman.</p>`,
		"tags":              []string{"mcp-uji"},
		"meta_description":  "Artikel MCP uji JuGoBlog untuk integrasi agent AI dengan checklist SEO lengkap, featured image, dan internal link yang rapi.",
		"focus_keyword":     "artikel MCP uji",
		"featured_image_id": mediaID,
	}))["data"].(map[string]any)
	postID := int64(created["id"].(float64))
	if created["status"] != "draft" || strings.Contains(created["content"].(string), "script") ||
		strings.Contains(created["content"].(string), "onclick") {
		t.Fatalf("draft MCP tidak aman/status salah: %v", created)
	}
	published := structured(tool(adminToken, "posts_publish", map[string]any{"id": postID}))["data"].(map[string]any)
	if published["status"] != "published" {
		t.Fatalf("publish MCP gagal: %v", published)
	}
	// Author: create selalu draft, tidak bisa publish, tidak bisa baca artikel admin.
	authorPost := structured(tool(authorToken, "posts_create", map[string]any{
		"title": "Draft Author MCP", "content": "<p>draft author</p>", "status": "published",
	}))["data"].(map[string]any)
	if authorPost["status"] != "draft" {
		t.Fatalf("author bisa publish lewat MCP: %v", authorPost)
	}
	if result := tool(authorToken, "posts_publish", map[string]any{"id": authorPost["id"]}); result["isError"] != true {
		t.Fatal("author bisa posts_publish")
	}
	// Author boleh mengirim artikelnya untuk review (pending, #61),
	// tetapi tetap tidak bisa menyetujui/menerbitkannya sendiri.
	pendingPost := structured(tool(authorToken, "posts_create", map[string]any{
		"title": "Pending Author MCP", "content": "<p>pending author</p>", "status": "pending",
	}))["data"].(map[string]any)
	if pendingPost["status"] != "pending" {
		t.Fatalf("author tidak bisa pending lewat MCP: %v", pendingPost)
	}
	if result := tool(authorToken, "posts_update", map[string]any{
		"id": pendingPost["id"], "status": "approved",
	}); result["isError"] == true {
		t.Fatalf("author update approved harus dipaksa draft, bukan error: %v", result["content"])
	}
	if got := structured(tool(authorToken, "posts_get", map[string]any{
		"id": pendingPost["id"],
	}))["data"].(map[string]any); got["status"] != "draft" {
		t.Fatalf("author bisa approve lewat MCP: %v", got)
	}
	if result := tool(authorToken, "posts_get", map[string]any{"id": postID}); result["isError"] != true {
		t.Fatal("author bisa membaca artikel admin lewat MCP")
	}
	// Komentar: seed pending, moderasi approve + balas.
	commentID := exec(`INSERT INTO comments (post_id,author_name,author_email,body,status,spam_score,ip_hash,user_agent)
		VALUES (?,'Pembaca','pembaca@test.local','Komentar uji MCP','pending',0,'hash','uji')`, postID)
	moderated := structured(tool(adminToken, "comments_moderate", map[string]any{"id": commentID, "status": "approved"}))["data"].(map[string]any)
	if moderated["status"] != "approved" {
		t.Fatalf("moderasi MCP gagal: %v", moderated)
	}
	reply := structured(tool(adminToken, "comments_reply", map[string]any{"id": commentID, "body": "Terima kasih sudah membaca."}))["data"].(map[string]any)
	if reply["parent_id"].(float64) != float64(commentID) || reply["status"] != "approved" {
		t.Fatalf("balasan MCP salah: %v", reply)
	}
	// Resources + site_info.
	if code, resp := call(adminToken, "resources/list", nil); code != 200 ||
		len(resp["result"].(map[string]any)["resources"].([]any)) < 3 {
		t.Fatalf("resources/list = %d %v", code, resp)
	}
	info := structured(tool(adminToken, "site_info", map[string]any{}))
	if info["token"].(map[string]any)["role"] != "admin" {
		t.Fatalf("site_info token salah: %v", info["token"])
	}
	// Audit MCP tercatat.
	var audits int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_logs WHERE action LIKE 'mcp.%'`).Scan(&audits)
	if audits == 0 {
		t.Fatal("audit MCP tidak tercatat")
	}
}

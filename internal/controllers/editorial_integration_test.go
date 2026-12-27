package controllers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/controllers"
	"github.com/junandia/jugoblog/internal/database"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/routes"
	"github.com/junandia/jugoblog/internal/views"
)

// ed61SEOContent isi artikel ±800 kata yang lolos checklist
// pra-terbit SEO (tanpa cek "fail") bila judul/slug/meta/frasa
// kunci/featured image pemanggil juga sehat: intro wajib memuat
// frasa kunci, ada H2+FAQ, 2 internal link, gambar ber-alt.
func ed61SEOContent(intro string) string {
	sentence := "Langkah ini membantu pembaca memahami proses dengan aman dan cepat. "
	para := "<p>" + strings.Repeat(sentence, 5) + "</p>"
	var b strings.Builder
	b.WriteString("<p>" + intro + " " + strings.Repeat(sentence, 4) + "</p>")
	b.WriteString("<h2>Persiapan dan Langkah Awal</h2>")
	for i := 0; i < 5; i++ {
		b.WriteString(para)
	}
	b.WriteString(`<p>Baca juga <a href="/cara-backup-data/">panduan backup data</a> dan ` +
		`<a href="/tips-android/">tips Android</a> kami. ` +
		`Sumber resmi ada di <a href="https://support.google.com/">pusat bantuan Google</a>.</p>`)
	b.WriteString(`<img src="/uploads/ed61-isi.jpg" alt="Ilustrasi pendukung artikel">`)
	b.WriteString("<h2>Langkah Berikutnya</h2><h3>Detail Langkah</h3>")
	for i := 0; i < 6; i++ {
		b.WriteString(para)
	}
	b.WriteString("<h2>FAQ</h2>")
	b.WriteString("<p>Apakah aman? Ya, ikuti langkahnya dengan tenang dan teliti.</p>")
	for i := 0; i < 4; i++ {
		b.WriteString(para)
	}
	return b.String()
}

const (
	ed61Title = "Cara Reset HP yang Aman Tanpa Kehilangan Data"
	ed61Meta  = "Cara reset HP yang aman tanpa kehilangan data penting. Ikuti langkah persiapan, backup, dan reset pabrik berikut ini dengan mudah."
	ed61Intro = "Cara reset HP yang aman bisa dilakukan sendiri di rumah."
)

// Integrasi kartu #61: workflow editorial (author draft/pending,
// editor approve/minta revisi, gerbang SEO pra-terbit di form+API),
// komentar internal + reviewer, kalender editorial per
// kategori/author, audit transisi.
// Gate JUGOBLOG_TEST_EDITORIAL=1, DB_NAME wajib mengandung "test".
func TestEditorialWorkflowIntegration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_EDITORIAL") != "1" {
		t.Skip("JUGOBLOG_TEST_EDITORIAL != 1")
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
	exec(`DELETE FROM posts WHERE slug LIKE '%-ed61%' OR slug LIKE 'ed61-%'`)
	exec(`DELETE FROM media WHERE file_name LIKE 'ed61-%'`)
	exec(`DELETE FROM categories WHERE slug LIKE 'ed61-%'`)
	exec(`DELETE FROM users WHERE username LIKE 'ed61%'`)

	mkUser := func(username, role, display string) int64 {
		return exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role,is_active)
			VALUES (?,?, 'x', ?, ?, ?, 1)`,
			username, username+"@test.local", display, username, role)
	}
	adminID := mkUser("ed61admin", "admin", "Admin Ed61")
	editorID := mkUser("ed61editor", "editor", "Editor Ed61")
	authorID := mkUser("ed61author", "author", "Author Ed61")
	author2ID := mkUser("ed61author2", "author", "Author2 Ed61")
	_ = adminID
	catID := exec(`INSERT INTO categories (name,slug) VALUES ('Kategori Ed61','ed61-kat')`)
	// Featured image milik author: editor/admin tetap bisa memakainya.
	mediaID := exec(`INSERT INTO media (file_name,file_path,mime_type,file_size,alt_text,uploaded_by)
		VALUES ('ed61-featured.jpg','/uploads/ed61-featured.jpg','image/jpeg',10,'Thumbnail cara reset HP',?)`, authorID)

	store := models.NewStore(db)
	_ = store.SetSettings(ctx, map[string]string{"installed_at": "2026-12-28"})
	sids := map[int64]string{
		editorID:  strings.Repeat("1", 64),
		authorID:  strings.Repeat("2", 64),
		author2ID: strings.Repeat("3", 64),
	}
	for uid, sid := range sids {
		exec(`DELETE FROM sessions WHERE id=?`, sid)
		if err := store.CreateSession(ctx, sid, uid, time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	authorToken, editorToken := "jgb_ed61_author_uji", "jgb_ed61_editor_uji"
	if _, err := store.CreateAPITokenForUser(ctx, "ed61-author-uji",
		controllers.TokenHash(authorToken), "posts:read,posts:write", authorID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateAPITokenForUser(ctx, "ed61-editor-uji",
		controllers.TokenHash(editorToken), "posts:read,posts:write", editorID); err != nil {
		t.Fatal(err)
	}

	vw, err := views.New()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(routes.New(controllers.NewApp(vw, store, cfg)))
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	csrf := &http.Cookie{Name: "jugoblog_csrf", Value: "token-csrf-ed61"}
	cookie := func(uid int64) *http.Cookie {
		return &http.Cookie{Name: "jugoblog_session", Value: sids[uid]}
	}
	do := func(method, path string, form url.Values, uid int64) (int, string, string) {
		var body io.Reader
		if form != nil {
			if form.Get("csrf") == "" {
				form.Set("csrf", "token-csrf-ed61")
			}
			body = strings.NewReader(form.Encode())
		}
		req, _ := http.NewRequest(method, srv.URL+path, body)
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		req.AddCookie(csrf)
		if uid > 0 {
			req.AddCookie(cookie(uid))
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(raw), resp.Header.Get("Location")
	}
	goodForm := func(slug, status, publishedAt string) url.Values {
		return url.Values{
			"title": {ed61Title}, "slug": {slug},
			"excerpt": {"Ringkasan cara reset HP."},
			"content": {ed61SEOContent(ed61Intro)},
			"type":    {"post"}, "language": {"id"}, "status": {status},
			"author_id":        {strconv.FormatInt(authorID, 10)},
			"category_id":      {strconv.FormatInt(catID, 10)},
			"translation_of":   {"-1"},
			"meta_description": {ed61Meta}, "focus_keyword": {"cara reset HP"},
			"featured_media_id": {strconv.FormatInt(mediaID, 10)},
			"featured_alt":      {"Thumbnail cara reset HP"},
			"published_at":      {publishedAt},
		}
	}
	postBySlug := func(slug string) models.Post {
		var id int64
		if err := db.QueryRowContext(ctx,
			`SELECT id FROM posts WHERE slug=?`, slug).Scan(&id); err != nil {
			t.Fatalf("post %s tidak ada: %v", slug, err)
		}
		post, err := store.GetPostAdmin(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return post
	}
	editPath := func(id int64) string {
		return "/admin/posts/" + strconv.FormatInt(id, 10) + "/edit"
	}

	// --- Author kirim pending; belum tampil publik ---
	code, body, _ := do(http.MethodPost, "/admin/posts/new",
		goodForm("cara-reset-hp-ed61-utama", "pending", "2027-03-15T09:00"), authorID)
	if code != http.StatusSeeOther {
		t.Fatalf("author buat pending = %d: %.400s", code, body)
	}
	main := postBySlug("cara-reset-hp-ed61-utama")
	if main.Status != "pending" || main.AuthorID != authorID {
		t.Fatalf("post utama status/author = %s/%d, mau pending/%d", main.Status, main.AuthorID, authorID)
	}
	if code, _, _ = do(http.MethodGet, "/cara-reset-hp-ed61-utama/", nil, 0); code != http.StatusNotFound {
		t.Fatalf("pending tampil publik = %d, mau 404", code)
	}

	// --- Author tidak bisa publish/approve/reviewer lewat form ---
	code, body, _ = do(http.MethodPost, editPath(main.ID),
		goodForm("cara-reset-hp-ed61-utama", "published", "2027-03-15T09:00"), authorID)
	if code != http.StatusSeeOther {
		t.Fatalf("author paksa publish = %d: %.400s", code, body)
	}
	if got := postBySlug("cara-reset-hp-ed61-utama"); got.Status != "draft" {
		t.Fatalf("author lolos publish: status=%s, mau draft", got.Status)
	}
	workflow := func(id int64, action string, uid int64) (int, string) {
		code, _, loc := do(http.MethodPost,
			"/admin/posts/"+strconv.FormatInt(id, 10)+"/workflow",
			url.Values{"action": {action}}, uid)
		return code, loc
	}
	if code, _ = workflow(main.ID, "submit_review", authorID); code != http.StatusSeeOther {
		t.Fatalf("author submit_review = %d", code)
	}
	if got := postBySlug("cara-reset-hp-ed61-utama"); got.Status != "pending" {
		t.Fatalf("setelah submit_review status=%s, mau pending", got.Status)
	}
	if code, _ = workflow(main.ID, "approve", authorID); code != http.StatusForbidden {
		t.Fatalf("author approve = %d, mau 403", code)
	}
	if code, _, _ = do(http.MethodPost,
		"/admin/posts/"+strconv.FormatInt(main.ID, 10)+"/reviewer",
		url.Values{"reviewer_id": {strconv.FormatInt(editorID, 10)}}, authorID); code != http.StatusForbidden {
		t.Fatalf("author tugaskan reviewer = %d, mau 403", code)
	}

	// --- Editor tugaskan reviewer + komentar internal dua arah ---
	code, _, _ = do(http.MethodPost,
		"/admin/posts/"+strconv.FormatInt(main.ID, 10)+"/reviewer",
		url.Values{"reviewer_id": {strconv.FormatInt(editorID, 10)}}, editorID)
	if code != http.StatusSeeOther {
		t.Fatalf("editor tugaskan reviewer = %d", code)
	}
	if got := postBySlug("cara-reset-hp-ed61-utama"); got.ReviewerID != editorID || got.ReviewerName != "Editor Ed61" {
		t.Fatalf("reviewer tersimpan = %d/%q, mau %d/Editor Ed61", got.ReviewerID, got.ReviewerName, editorID)
	}
	commentPath := "/admin/posts/" + strconv.FormatInt(main.ID, 10) + "/editorial-comments"
	if code, _, _ = do(http.MethodPost, commentPath,
		url.Values{"body": {"Catatan internal ed61: periksa langkah backup."}}, editorID); code != http.StatusSeeOther {
		t.Fatalf("editor komentar internal = %d", code)
	}
	if code, _, _ = do(http.MethodPost, commentPath,
		url.Values{"body": {"Siap, sudah saya perbaiki."}}, authorID); code != http.StatusSeeOther {
		t.Fatalf("author komentar internal = %d", code)
	}
	if code, _, _ = do(http.MethodPost, commentPath,
		url.Values{"body": {"Saya author lain."}}, author2ID); code != http.StatusForbidden {
		t.Fatalf("author lain komentar internal = %d, mau 403", code)
	}
	if code, body, _ = do(http.MethodGet, editPath(main.ID), nil, editorID); code != 200 ||
		!strings.Contains(body, "Workflow Editorial") ||
		!strings.Contains(body, "Catatan internal ed61") ||
		!strings.Contains(body, "Editor Ed61") ||
		!strings.Contains(body, "Menunggu Review") {
		t.Fatalf("panel workflow editor = %d, isi tidak lengkap", code)
	}

	// --- Editor approve -> minta revisi -> submit -> approve ---
	if code, loc := workflow(main.ID, "approve", editorID); code != http.StatusSeeOther ||
		strings.Contains(loc, "error=") {
		t.Fatalf("editor approve artikel sehat = %d Location %q", code, loc)
	}
	if got := postBySlug("cara-reset-hp-ed61-utama"); got.Status != "approved" {
		t.Fatalf("setelah approve status=%s, mau approved", got.Status)
	}
	if code, _, _ = do(http.MethodGet, "/cara-reset-hp-ed61-utama/", nil, 0); code != http.StatusNotFound {
		t.Fatalf("approved tampil publik = %d, mau 404", code)
	}
	if code, _ = workflow(main.ID, "request_revision", editorID); code != http.StatusSeeOther {
		t.Fatalf("editor minta revisi = %d", code)
	}
	if got := postBySlug("cara-reset-hp-ed61-utama"); got.Status != "draft" {
		t.Fatalf("setelah minta revisi status=%s, mau draft", got.Status)
	}
	if code, _ = workflow(main.ID, "submit_review", authorID); code != http.StatusSeeOther {
		t.Fatalf("author submit ulang = %d", code)
	}
	if code, _ = workflow(main.ID, "approve", editorID); code != http.StatusSeeOther {
		t.Fatalf("editor approve ulang = %d", code)
	}

	// --- Dari approved: editor jadwalkan lalu terbitkan ---
	code, body, _ = do(http.MethodPost, editPath(main.ID),
		goodForm("cara-reset-hp-ed61-utama", "scheduled", "2027-03-15T09:00"), editorID)
	if code != http.StatusSeeOther {
		t.Fatalf("editor jadwalkan = %d: %.400s", code, body)
	}
	if got := postBySlug("cara-reset-hp-ed61-utama"); got.Status != "scheduled" {
		t.Fatalf("setelah jadwal status=%s, mau scheduled", got.Status)
	}
	// Tanggal lampau agar langsung tampil publik (published
	// bertanggal masa depan memang belum tampil).
	code, body, _ = do(http.MethodPost, editPath(main.ID),
		goodForm("cara-reset-hp-ed61-utama", "published", "2026-12-20T09:00"), editorID)
	if code != http.StatusSeeOther {
		t.Fatalf("editor terbitkan = %d: %.400s", code, body)
	}
	if code, body, _ = do(http.MethodGet, "/cara-reset-hp-ed61-utama/", nil, 0); code != 200 ||
		strings.Contains(body, "Catatan internal ed61") {
		t.Fatalf("artikel terbit publik = %d / komentar internal bocor", code)
	}

	// --- Artikel SEO buruk: approve + publish ditolak, status utuh ---
	code, _, _ = do(http.MethodPost, "/admin/posts/new", url.Values{
		"title": {"Buruk Ed61"}, "slug": {"ed61-buruk"},
		"content": {"<p>isi</p>"}, "type": {"post"}, "language": {"id"},
		"status": {"pending"}, "author_id": {strconv.FormatInt(authorID, 10)},
		"category_id": {strconv.FormatInt(catID, 10)}, "translation_of": {"-1"},
	}, authorID)
	if code != http.StatusSeeOther {
		t.Fatalf("author buat pending buruk = %d", code)
	}
	bad := postBySlug("ed61-buruk")
	if code, loc := workflow(bad.ID, "approve", editorID); code != http.StatusSeeOther ||
		!strings.Contains(loc, "error=") || !strings.Contains(loc, "checklist") {
		t.Fatalf("approve artikel buruk = %d Location %q, mau ditolak checklist", code, loc)
	}
	if got := postBySlug("ed61-buruk"); got.Status != "pending" {
		t.Fatalf("approve buruk mengubah status jadi %s, mau pending", got.Status)
	}
	code, body, _ = do(http.MethodPost, editPath(bad.ID), url.Values{
		"title": {"Buruk Ed61"}, "slug": {"ed61-buruk"},
		"content": {"<p>isi</p>"}, "type": {"post"}, "language": {"id"},
		"status": {"published"}, "author_id": {strconv.FormatInt(authorID, 10)},
		"category_id": {strconv.FormatInt(catID, 10)}, "translation_of": {"-1"},
	}, editorID)
	if code != http.StatusUnprocessableEntity || !strings.Contains(body, "checklist pra-terbit") {
		t.Fatalf("publish artikel buruk = %d, mau 422 checklist: %.400s", code, body)
	}
	if got := postBySlug("ed61-buruk"); got.Status != "pending" {
		t.Fatalf("publish buruk mengubah status jadi %s, mau pending", got.Status)
	}

	// --- API: author pending boleh, publish dipaksa draft;
	// editor publish buruk 422, publish sehat 201 ---
	apiCall := func(token, method, path string, payload map[string]any) (int, map[string]any) {
		raw, _ := json.Marshal(payload)
		req, _ := http.NewRequest(method, srv.URL+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		out := map[string]any{}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	goodAPI := func(slug, status string) map[string]any {
		return map[string]any{
			"title": ed61Title, "slug": slug, "content": ed61SEOContent(ed61Intro),
			"status": status, "meta_description": ed61Meta,
			"focus_keyword": "cara reset HP", "featured_image_id": mediaID,
			"category_slug": "ed61-kat", "published_at": "2027-03-20 10:00",
		}
	}
	code, out := apiCall(authorToken, http.MethodPost, "/api/v1/posts",
		goodAPI("cara-reset-hp-ed61-api-pending", "pending"))
	if code != http.StatusCreated || out["status"] != "pending" {
		t.Fatalf("author API pending = %d %v", code, out)
	}
	code, out = apiCall(authorToken, http.MethodPost, "/api/v1/posts",
		goodAPI("cara-reset-hp-ed61-api-paksa", "published"))
	if code != http.StatusCreated || out["status"] != "draft" {
		t.Fatalf("author API paksa publish = %d %v, mau draft", code, out)
	}
	code, out = apiCall(editorToken, http.MethodPost, "/api/v1/posts", map[string]any{
		"title": "Buruk API Ed61", "slug": "ed61-api-buruk",
		"content": "<p>x</p>", "status": "published",
	})
	if code != http.StatusUnprocessableEntity ||
		!strings.Contains(out["error"].(string), "checklist pra-terbit") {
		t.Fatalf("editor API publish buruk = %d %v, mau 422 checklist", code, out)
	}
	code, out = apiCall(editorToken, http.MethodPost, "/api/v1/posts",
		goodAPI("cara-reset-hp-ed61-api-terbit", "published"))
	if code != http.StatusCreated || out["status"] != "published" {
		t.Fatalf("editor API publish sehat = %d %v", code, out)
	}

	// --- Kalender editorial Maret 2027 + filter ---
	exec(`INSERT INTO posts (author_id,category_id,type,title,slug,content,status,published_at)
		VALUES (?,?, 'post','Kalender Pending Ed61','ed61-kalender-pending','<p>x</p>','pending','2027-03-10 08:00:00')`,
		authorID, catID)
	exec(`INSERT INTO posts (author_id,type,title,slug,content,status,published_at)
		VALUES (?, 'post','Kalender Approved Ed61','ed61-kalender-approved','<p>x</p>','approved','2027-03-11 08:00:00')`,
		editorID)
	code, body, _ = do(http.MethodGet, "/admin/calendar?month=2027-03", nil, editorID)
	if code != 200 || !strings.Contains(body, "Kalender Editorial") ||
		!strings.Contains(body, ed61Title) ||
		!strings.Contains(body, "Kalender Pending Ed61") ||
		!strings.Contains(body, "Kalender Approved Ed61") ||
		!strings.Contains(body, "Menunggu Review") ||
		!strings.Contains(body, "Disetujui") ||
		strings.Contains(body, "Buruk Ed61") {
		t.Fatalf("kalender editor = %d, isi tidak sesuai", code)
	}
	code, body, _ = do(http.MethodGet,
		"/admin/calendar?month=2027-03&category="+strconv.FormatInt(catID, 10), nil, editorID)
	if code != 200 || !strings.Contains(body, "Kalender Pending Ed61") ||
		strings.Contains(body, "Kalender Approved Ed61") {
		t.Fatalf("kalender filter kategori = %d", code)
	}
	code, body, _ = do(http.MethodGet,
		"/admin/calendar?month=2027-03&author="+strconv.FormatInt(authorID, 10), nil, editorID)
	if code != 200 || !strings.Contains(body, "Kalender Pending Ed61") ||
		strings.Contains(body, "Kalender Approved Ed61") {
		t.Fatalf("kalender filter author = %d", code)
	}
	// Author hanya artikel sendiri, filter author lain diabaikan.
	code, body, _ = do(http.MethodGet,
		"/admin/calendar?month=2027-03&author="+strconv.FormatInt(editorID, 10), nil, authorID)
	if code != 200 || !strings.Contains(body, "Kalender Pending Ed61") ||
		strings.Contains(body, "Kalender Approved Ed61") {
		t.Fatalf("kalender author bocor = %d", code)
	}

	// --- Dashboard + audit transisi ---
	if code, body, _ = do(http.MethodGet, "/admin/", nil, editorID); code != 200 ||
		!strings.Contains(body, "Menunggu Review") ||
		!strings.Contains(body, "Kalender Editorial") {
		t.Fatalf("dashboard editor = %d", code)
	}
	for _, action := range []string{
		"post.submit_review", "post.approve", "post.request_revision",
		"post.schedule", "post.publish", "post.assign_reviewer",
		"post.editorial_comment",
	} {
		var n int
		if err := db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM audit_logs WHERE action=? AND object_id=?`,
			action, main.ID).Scan(&n); err != nil || n == 0 {
			t.Errorf("audit %s untuk post utama = %d err=%v, mau >=1", action, n, err)
		}
	}
}

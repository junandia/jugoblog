package controllers_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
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

// Integrasi kartu #58 Optimasi Gambar v2: upload foto besar ->
// varian 320/640/960/1280 terbentuk ukuran benar; srcset tampil
// di home (hero+kartu) dan artikel (featured+isi) dengan
// preload/fetchpriority/lazy/width/height; regenerasi media lama
// bekerja + laporan hemat; RBAC author tidak bisa regenerasi
// media orang lain. Gate JUGOBLOG_TEST_MEDIA58=1, DB test bersih.
func TestMediaVariants58Integration(t *testing.T) {
	if os.Getenv("JUGOBLOG_TEST_MEDIA58") != "1" {
		t.Skip("JUGOBLOG_TEST_MEDIA58 != 1")
	}
	cfg := config.Load()
	if !strings.Contains(cfg.DBName, "test") {
		t.Fatalf("DB_NAME %q tidak mengandung 'test'", cfg.DBName)
	}
	cfg.UploadDir = t.TempDir()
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
	exec(`DELETE FROM posts WHERE slug LIKE 'm58-%'`)
	exec(`DELETE FROM media WHERE file_name LIKE 'm58-%'`)
	mkUser := func(username, role string) int64 {
		exec(`INSERT INTO users (username,email,password_hash,display_name,slug,role)
			VALUES (?,?, 'x', ?, ?, ?)
			ON DUPLICATE KEY UPDATE role=VALUES(role)`,
			username, username+"@test.local", username, username, role)
		var id int64
		if err := db.QueryRowContext(ctx,
			`SELECT id FROM users WHERE username=?`, username).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	adminID := mkUser("m58-admin", "admin")
	authorID := mkUser("m58-author", "author")
	store := models.NewStore(db)
	mkSession := func(userID int64, token string) {
		exec(`DELETE FROM sessions WHERE id=?`, token)
		if err := store.CreateSession(ctx, token, userID, time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	adminSess := strings.Repeat("c", 64)
	authorSess := strings.Repeat("d", 64)
	mkSession(adminID, adminSess)
	mkSession(authorID, authorSess)
	v, err := views.New()
	if err != nil {
		t.Fatal(err)
	}
	handler := routes.New(controllers.NewApp(v, store, cfg))
	do := func(sess, method, path string, form url.Values) *httptest.ResponseRecorder {
		var body *strings.Reader
		if form != nil {
			form.Set("csrf", "token-uji")
			body = strings.NewReader(form.Encode())
		} else {
			body = strings.NewReader("")
		}
		req := httptest.NewRequest(method, path, body)
		if form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if sess != "" {
			req.AddCookie(&http.Cookie{Name: "jugoblog_session", Value: sess})
		}
		req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-uji"})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// Foto contoh besar 1920x1280 mirip foto (gradien + noise).
	photo := image.NewRGBA(image.Rect(0, 0, 1920, 1280))
	seed := uint32(999)
	for y := 0; y < 1280; y++ {
		for x := 0; x < 1920; x++ {
			seed = seed*1664525 + 1013904223
			n := int(uint8(seed>>24)) / 4
			photo.Set(x, y, color.RGBA{uint8((x*255/1920 + n) % 256),
				uint8((y*255/1280 + n) % 256), uint8(((x+y)*255/3200 + n) % 256), 255})
		}
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, photo, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatal(err)
	}

	// 1) Upload lewat media library sebagai admin.
	var mp bytes.Buffer
	mw := multipart.NewWriter(&mp)
	_ = mw.WriteField("csrf", "token-uji")
	_ = mw.WriteField("alt_text", "Foto uji 58")
	fw, _ := mw.CreateFormFile("media_file", "m58-foto.jpg")
	_, _ = fw.Write(jpg.Bytes())
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/admin/media", &mp)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: "jugoblog_session", Value: adminSess})
	req.AddCookie(&http.Cookie{Name: "jugoblog_csrf", Value: "token-uji"})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("upload media %d body=%s", rec.Code, rec.Body.String())
	}
	media, err := store.ListMedia(ctx, 10)
	if err != nil || len(media) == 0 {
		t.Fatalf("list media: %v", err)
	}
	m := media[0]
	if m.Width != 1920 || m.Height != 1280 {
		t.Errorf("dimensi media %dx%d, mau 1920x1280", m.Width, m.Height)
	}
	wantW := []int{320, 640, 960, 1280}
	if len(m.Variants) != len(wantW) {
		t.Fatalf("varian upload = %d, mau %d (%+v)", len(m.Variants), len(wantW), m.Variants)
	}
	for i, v := range m.Variants {
		if v.Width != wantW[i] || v.Height != 1280*wantW[i]/1920 {
			t.Errorf("varian[%d] %dx%d, mau %dx%d", i, v.Width, v.Height, wantW[i], 1280*wantW[i]/1920)
		}
		if v.Format != "webp-lossy" {
			t.Errorf("varian %dw format %q, mau webp-lossy", v.Width, v.Format)
		}
		abs := filepath.Join(cfg.UploadDir, strings.TrimPrefix(v.Path, "/uploads/"))
		data, err := os.ReadFile(abs)
		if err != nil {
			t.Errorf("file varian %s: %v", v.Path, err)
			continue
		}
		if int64(len(data)) != v.Size || string(data[12:16]) != "VP8 " {
			t.Errorf("varian %dw size/chunk salah: %d byte chunk %q", v.Width, len(data), data[12:16])
		}
		if v.Size >= m.FileSize {
			t.Errorf("varian %dw (%d) tidak lebih kecil dari original (%d)", v.Width, v.Size, m.FileSize)
		}
	}
	if srcset := m.Srcset(); !strings.Contains(srcset, "320w") ||
		!strings.Contains(srcset, "1280w") || !strings.Contains(srcset, "1600w") {
		t.Errorf("srcset media salah: %s", srcset)
	}

	// 2) Artikel featured media itu + gambar isi dari library.
	postID := exec(`INSERT INTO posts (author_id,type,title,slug,excerpt,content,status,published_at,featured_image_id)
		VALUES (?,'post','Artikel M58','m58-artikel','Ringkasan',?,'published',NOW(),?)`,
		adminID, fmt.Sprintf(`<p>Isi</p><p><img src="%s" alt="Foto isi"></p><p><img src="https://luar.example/x.jpg" alt="Luar"></p>`, m.FilePath), m.ID)
	_ = postID
	// Artikel kedua agar kartu grid tampil di home.
	exec(`INSERT INTO posts (author_id,type,title,slug,excerpt,content,status,published_at,featured_image_id)
		VALUES (?,'post','Artikel M58 Dua','m58-artikel-dua','Ringkasan','<p>Isi</p>','published',NOW(),?)`,
		adminID, m.ID)

	home := do("", "GET", "/", nil)
	if home.Code != 200 {
		t.Fatalf("home %d", home.Code)
	}
	homeBody := home.Body.String()
	for _, want := range []string{"srcset=", "320w", "640w", "960w", "1280w",
		`sizes="(max-width: 980px) 100vw, 760px"`, // hero
		`fetchpriority="high"`, `rel="preload"`, "imagesrcset=",
		`width="1920"`, `height="1280"`, `loading="lazy"`} {
		if !strings.Contains(homeBody, want) {
			t.Errorf("home tidak berisi %q", want)
		}
	}
	art := do("", "GET", "/m58-artikel/", nil)
	if art.Code != 200 {
		t.Fatalf("artikel %d", art.Code)
	}
	artBody := art.Body.String()
	for _, want := range []string{"srcset=", "1280w",
		`sizes="(max-width: 980px) 100vw, 800px"`, // featured + isi
		`fetchpriority="high"`, `rel="preload"`, "imagesrcset=",
		`width="1920"`, `height="1280"`, `loading="lazy"`, "decoding="} {
		if !strings.Contains(artBody, want) {
			t.Errorf("artikel tidak berisi %q", want)
		}
	}
	// Gambar eksternal tidak diperkaya srcset.
	if strings.Contains(artBody, `luar.example/x.jpg" alt="Luar" srcset`) {
		t.Error("gambar eksternal ikut diperkaya")
	}

	// 3) Media lama tanpa varian -> regenerasi 1 klik + laporan.
	legacyDir := filepath.Join(cfg.UploadDir, "2020", "01")
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	legacyPath := filepath.Join(legacyDir, "m58-lama.jpg")
	if err := os.WriteFile(legacyPath, jpg.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	legacyID := exec(`INSERT INTO media (file_name,file_path,mime_type,file_size,uploaded_by)
		VALUES ('m58-lama.jpg','/uploads/2020/01/m58-lama.jpg','image/jpeg',?,?)`,
		jpg.Len(), adminID)
	// Media eksternal impor: harus dilewati, bukan error.
	exec(`INSERT INTO media (file_name,file_path,mime_type,file_size,uploaded_by)
		VALUES ('m58-impor.jpg','https://lama.example/wp-content/m58-impor.jpg','image/jpeg',12345,?)`, adminID)

	// RBAC: author tidak bisa regenerasi media admin per item.
	if rec := do(authorSess, "POST",
		"/admin/media/"+strconv.FormatInt(legacyID, 10)+"/regenerate", url.Values{}); rec.Code != 403 {
		t.Errorf("author regenerasi media orang lain %d, mau 403", rec.Code)
	}
	// Tanpa login: diarahkan login / ditolak, tidak memproses.
	if rec := do("", "POST", "/admin/media/regenerate", url.Values{}); rec.Code == 200 {
		t.Error("regenerasi tanpa login berhasil 200")
	}

	rec = do(adminSess, "POST", "/admin/media/regenerate", url.Values{})
	if rec.Code != 200 {
		t.Fatalf("regenerasi %d body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"Laporan regenerasi", "hemat", "m58-lama.jpg", "dilewati"} {
		if !strings.Contains(body, want) {
			t.Errorf("laporan regenerasi tidak berisi %q", want)
		}
	}
	legacy, err := store.GetMedia(ctx, legacyID)
	if err != nil {
		t.Fatal(err)
	}
	if len(legacy.Variants) != 4 || legacy.WebPPath == "" || legacy.Width != 1920 {
		t.Errorf("media lama sesudah regenerasi: varian=%d webp=%q %dx%d",
			len(legacy.Variants), legacy.WebPPath, legacy.Width, legacy.Height)
	}
	// Original utuh (byte sama).
	after, _ := os.ReadFile(legacyPath)
	if !bytes.Equal(after, jpg.Bytes()) {
		t.Error("file original berubah sesudah regenerasi")
	}
	// Idempoten: klik kedua hasil sama, tetap 4 varian.
	rec = do(adminSess, "POST", "/admin/media/regenerate", url.Values{})
	if rec.Code != 200 {
		t.Fatalf("regenerasi kedua %d", rec.Code)
	}
	legacy2, _ := store.GetMedia(ctx, legacyID)
	if len(legacy2.Variants) != 4 {
		t.Errorf("varian sesudah regenerasi kedua = %d, mau 4", len(legacy2.Variants))
	}
	for i := range legacy.Variants {
		if legacy.Variants[i].Size != legacy2.Variants[i].Size {
			t.Errorf("varian %dw berubah ukuran antar-regenerasi: %d -> %d",
				legacy.Variants[i].Width, legacy.Variants[i].Size, legacy2.Variants[i].Size)
		}
	}
}

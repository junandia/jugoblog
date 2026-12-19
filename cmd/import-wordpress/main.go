// Importer WordPress -> JuGoBlog (staging).
// Membaca database WordPress secara READ-ONLY (hanya SELECT) dan
// menulis ke database JuGoBlog tujuan (env DB_*). Sumber dari env
// WP_DB_HOST/WP_DB_PORT/WP_DB_NAME/WP_DB_USER/WP_DB_PASSWORD,
// prefix tabel WP_TABLE_PREFIX (default wp_).
// Idempotent: dijalankan ulang memperbarui berdasarkan slug/username.
// Media: URL + alt text featured image ikut pindah; file gambarnya
// sendiri tetap dilayani dari URL WordPress lama sampai migrasi media
// fisik dilakukan (dicatat jujur di kartu importer).
package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/controllers"
	"github.com/junandia/jugoblog/internal/database"
	"github.com/junandia/jugoblog/internal/models"
)

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func main() {
	ctx := context.Background()
	prefix := envOr("WP_TABLE_PREFIX", "wp_")
	wpDSN := fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?parseTime=true&loc=Asia%%2FJakarta&charset=utf8mb4",
		os.Getenv("WP_DB_USER"), os.Getenv("WP_DB_PASSWORD"),
		envOr("WP_DB_HOST", "db"), envOr("WP_DB_PORT", "3306"), os.Getenv("WP_DB_NAME"))
	wp, err := sql.Open("mysql", wpDSN)
	if err != nil {
		log.Fatal(err)
	}
	defer wp.Close()
	if err := wp.PingContext(ctx); err != nil {
		log.Fatalf("ping WordPress DB: %v", err)
	}
	cfg := config.Load()
	target, err := database.Open(ctx, cfg)
	if err != nil {
		log.Fatalf("database tujuan: %v", err)
	}
	defer target.Close()
	if _, err := database.Migrate(ctx, target); err != nil {
		log.Fatalf("migration tujuan: %v", err)
	}
	store := models.NewStore(target)

	// --- Users ---
	userMap := map[int64]int64{} // wp id -> jugoblog id
	rows, err := wp.QueryContext(ctx, fmt.Sprintf(
		"SELECT ID, user_login, user_email, display_name, user_nicename FROM %susers", prefix))
	if err != nil {
		log.Fatal(err)
	}
	type wpUser struct {
		id                              int64
		login, email, display, nicename string
	}
	var wpUsers []wpUser
	for rows.Next() {
		var u wpUser
		if err := rows.Scan(&u.id, &u.login, &u.email, &u.display, &u.nicename); err != nil {
			log.Fatal(err)
		}
		wpUsers = append(wpUsers, u)
	}
	rows.Close()
	for _, u := range wpUsers {
		slug := u.nicename
		if slug == "" {
			slug = models.Slugify(u.display)
		}
		// Password WP tidak dipindah; akun terkunci hash acak.
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		hash, _ := controllers.HashPassword(hex.EncodeToString(b))
		id, err := store.UpsertUser(ctx, models.User{
			Username: u.login, Email: u.email, PasswordHash: "",
			DisplayName: u.display, Slug: slug, Role: "author",
		})
		if err != nil {
			// User mungkin sudah ada dari seed dengan username beda;
			// coba ambil by slug.
			if existing, e2 := store.UserBySlug(ctx, slug); e2 == nil {
				userMap[u.id] = existing.ID
				continue
			}
			log.Fatalf("impor user %s: %v", u.login, err)
		}
		// Set hash acak hanya bila user baru (password_hash kosong tidak
		// menimpa; untuk user baru dari UpsertUser hash-nya kosong).
		_, _ = target.ExecContext(ctx,
			"UPDATE users SET password_hash=? WHERE id=? AND password_hash=''", hash, id)
		userMap[u.id] = id
	}
	log.Printf("users terimpor: %d", len(userMap))

	// --- Kategori & tag ---
	catMap := map[int64]int64{}
	tagMap := map[int64]int64{}
	rows, err = wp.QueryContext(ctx, fmt.Sprintf(
		`SELECT t.term_id, t.name, t.slug, tt.taxonomy, tt.description
		 FROM %sterms t JOIN %sterm_taxonomy tt ON tt.term_id=t.term_id
		 WHERE tt.taxonomy IN ('category','post_tag') ORDER BY tt.taxonomy, tt.term_id`, prefix, prefix))
	if err != nil {
		log.Fatal(err)
	}
	type wpTerm struct {
		id                    int64
		name, slug, tax, desc string
	}
	var terms []wpTerm
	for rows.Next() {
		var t wpTerm
		if err := rows.Scan(&t.id, &t.name, &t.slug, &t.tax, &t.desc); err != nil {
			log.Fatal(err)
		}
		terms = append(terms, t)
	}
	rows.Close()
	for _, t := range terms {
		if t.tax == "category" {
			if err := store.SaveCategory(ctx, models.Category{
				Name: t.name, Slug: t.slug, Description: t.desc,
			}); err != nil {
				// Mungkin sudah ada dari seed; ambil id-nya.
				log.Printf("kategori %s: %v (lanjut)", t.slug, err)
			}
			cats, _ := store.Categories(ctx)
			for _, c := range cats {
				if c.Slug == t.slug {
					catMap[t.id] = c.ID
				}
			}
		} else {
			tag, err := store.EnsureTagWithSlug(ctx, t.name, t.slug)
			if err != nil {
				log.Fatalf("impor tag %s: %v", t.slug, err)
			}
			tagMap[t.id] = tag.ID
		}
	}
	log.Printf("kategori terimpor: %d, tag terimpor: %d", len(catMap), len(tagMap))

	// --- Posts & pages publish/future ---
	type wpPost struct {
		id, author                      int64
		date                            time.Time
		content, title, excerpt, status string
		slug, typ                       string
	}
	rows, err = wp.QueryContext(ctx, fmt.Sprintf(
		`SELECT ID, post_author, post_date, post_content, post_title,
		 post_excerpt, post_status, post_name, post_type
		 FROM %sposts
		 WHERE post_type IN ('post','page') AND post_status IN ('publish','future')
		 ORDER BY post_date`, prefix))
	if err != nil {
		log.Fatal(err)
	}
	var posts []wpPost
	for rows.Next() {
		var p wpPost
		if err := rows.Scan(&p.id, &p.author, &p.date, &p.content, &p.title,
			&p.excerpt, &p.status, &p.slug, &p.typ); err != nil {
			log.Fatal(err)
		}
		posts = append(posts, p)
	}
	rows.Close()

	// Meta: thumbnail + Yoast.
	meta := map[int64]map[string]string{}
	rows, err = wp.QueryContext(ctx, fmt.Sprintf(
		`SELECT post_id, meta_key, meta_value FROM %spostmeta
		 WHERE meta_key IN ('_thumbnail_id','_yoast_wpseo_title','_yoast_wpseo_metadesc',
		 '_yoast_wpseo_focuskw','_yoast_wpseo_opengraph-image','_yoast_wpseo_canonical',
		 '_wp_attached_file','_wp_attachment_image_alt')`, prefix))
	if err != nil {
		log.Fatal(err)
	}
	for rows.Next() {
		var pid int64
		var k string
		var v sql.NullString
		if err := rows.Scan(&pid, &k, &v); err != nil {
			log.Fatal(err)
		}
		if meta[pid] == nil {
			meta[pid] = map[string]string{}
		}
		meta[pid][k] = v.String
	}
	rows.Close()

	// Attachment guid untuk featured image.
	attachMime := map[int64]string{}
	rows, err = wp.QueryContext(ctx, fmt.Sprintf(
		"SELECT ID, post_mime_type FROM %sposts WHERE post_type='attachment'", prefix))
	if err != nil {
		log.Fatal(err)
	}
	for rows.Next() {
		var id int64
		var mime string
		if err := rows.Scan(&id, &mime); err != nil {
			log.Fatal(err)
		}
		attachMime[id] = mime
	}
	rows.Close()

	// Relasi term per post.
	postCats := map[int64]int64{}
	postTags := map[int64][]int64{}
	rows, err = wp.QueryContext(ctx, fmt.Sprintf(
		`SELECT tr.object_id, tt.term_id, tt.taxonomy
		 FROM %sterm_relationships tr
		 JOIN %sterm_taxonomy tt ON tt.term_taxonomy_id=tr.term_taxonomy_id
		 WHERE tt.taxonomy IN ('category','post_tag') ORDER BY tr.object_id, tt.taxonomy, tt.term_id`, prefix, prefix))
	if err != nil {
		log.Fatal(err)
	}
	for rows.Next() {
		var obj, term int64
		var tax string
		if err := rows.Scan(&obj, &term, &tax); err != nil {
			log.Fatal(err)
		}
		if tax == "category" {
			if _, ok := postCats[obj]; !ok {
				postCats[obj] = term
			}
		} else {
			postTags[obj] = append(postTags[obj], term)
		}
	}
	rows.Close()

	siteURL := strings.TrimRight(envOr("WP_SITE_URL", "https://junandia.my.id"), "/")
	mediaCache := map[string]int64{}
	ensureMedia := func(url, alt, mime string) int64 {
		if url == "" {
			return 0
		}
		if id, ok := mediaCache[url]; ok {
			return id
		}
		var id int64
		err := target.QueryRowContext(ctx,
			"SELECT id FROM media WHERE file_path=? LIMIT 1", url).Scan(&id)
		if err == nil {
			mediaCache[url] = id
			return id
		}
		name := url[strings.LastIndex(url, "/")+1:]
		if mime == "" {
			mime = "image/jpeg"
		}
		id, err = store.CreateMedia(ctx, models.Media{
			FileName: name, FilePath: url, MimeType: mime, AltText: alt,
		}, 0)
		if err != nil {
			log.Printf("media %s: %v", url, err)
			return 0
		}
		mediaCache[url] = id
		return id
	}

	imported, withThumb, withSEO := 0, 0, 0
	for _, wp := range posts {
		status := "published"
		if wp.status == "future" {
			status = "scheduled"
		}
		p := models.Post{
			AuthorID: userMap[wp.author], Type: wp.typ, Language: "id", Title: wp.title,
			Slug: wp.slug, Excerpt: wp.excerpt, ContentHTML: wp.content,
			Status: status, PublishedAt: wp.date,
		}
		if p.AuthorID == 0 {
			users, _ := store.Users(ctx)
			if len(users) > 0 {
				p.AuthorID = users[0].ID
			}
		}
		if termID, ok := postCats[wp.id]; ok {
			p.CategoryID = catMap[termID]
		}
		for _, termID := range postTags[wp.id] {
			if id := tagMap[termID]; id > 0 {
				p.Tags = append(p.Tags, models.Tag{ID: id})
			}
		}
		m := meta[wp.id]
		p.MetaTitle = m["_yoast_wpseo_title"]
		p.MetaDescription = m["_yoast_wpseo_metadesc"]
		p.FocusKeyword = m["_yoast_wpseo_focuskw"]
		p.CanonicalURL = m["_yoast_wpseo_canonical"]
		if p.CanonicalURL == "" {
			// Yoast canonical kosong di semua post; generate dari slug.
			p.CanonicalURL = siteURL + "/" + p.Slug + "/"
		}
		if p.MetaTitle != "" || p.MetaDescription != "" || p.FocusKeyword != "" {
			withSEO++
		}
		if thumb := m["_thumbnail_id"]; thumb != "" {
			var thumbID int64
			fmt.Sscanf(thumb, "%d", &thumbID)
			// URL dari _wp_attached_file, BUKAN guid (40/111 guid WP
			// berupa URL halaman attachment, bukan file gambar).
			url := ""
			if f := meta[thumbID]["_wp_attached_file"]; f != "" {
				url = siteURL + "/wp-content/uploads/" + f
			}
			alt := meta[thumbID]["_wp_attachment_image_alt"]
			if id := ensureMedia(url, alt, attachMime[thumbID]); id > 0 {
				p.FeaturedImageID = id
				withThumb++
			}
		}
		if og := m["_yoast_wpseo_opengraph-image"]; og != "" {
			p.OGImageID = ensureMedia(og, "", "")
		}
		// Idempotent by slug + bahasa (impor selalu bahasa utama id;
		// versi en slug sama tidak ditimpa).
		var existingID int64
		if err := target.QueryRowContext(ctx,
			"SELECT id, COALESCE(translation_group_id,0) FROM posts WHERE slug=? AND language='id'", p.Slug).Scan(&existingID, &p.TranslationGroupID); err == nil {
			p.ID = existingID
		}
		if _, err := store.SavePost(ctx, p); err != nil {
			log.Fatalf("impor post %s: %v", p.Slug, err)
		}
		imported++
	}
	log.Printf("posts+pages terimpor: %d (featured image: %d, field SEO Yoast: %d, media unik: %d)",
		imported, withThumb, withSEO, len(mediaCache))
}

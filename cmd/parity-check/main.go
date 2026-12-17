// Cek paritas WordPress vs JuGoBlog staging: jumlah konten, sampel URL
// lama di staging app, sitemap, dan redirect. Read-only ke WordPress.
package main

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/database"
)

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func count(db *sql.DB, q string, args ...any) int {
	var n int
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		log.Printf("count %q: %v", q, err)
		return -1
	}
	return n
}

func main() {
	ctx := context.Background()
	prefix := envOr("WP_TABLE_PREFIX", "wp_")
	wp, err := sql.Open("mysql", fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?parseTime=true&charset=utf8mb4",
		os.Getenv("WP_DB_USER"), os.Getenv("WP_DB_PASSWORD"),
		envOr("WP_DB_HOST", "db"), envOr("WP_DB_PORT", "3306"), os.Getenv("WP_DB_NAME")))
	if err != nil {
		log.Fatal(err)
	}
	defer wp.Close()
	target, err := database.Open(ctx, config.Load())
	if err != nil {
		log.Fatal(err)
	}
	defer target.Close()
	staging := strings.TrimRight(envOr("STAGING_URL", "http://127.0.0.1:18081"), "/")

	fmt.Println("== Jumlah konten ==")
	fmt.Printf("WP post publish:        %d\n", count(wp, fmt.Sprintf(
		"SELECT COUNT(*) FROM %sposts WHERE post_type='post' AND post_status='publish'", prefix)))
	fmt.Printf("JuGoBlog post published:%d\n", count(target,
		"SELECT COUNT(*) FROM posts WHERE type='post' AND status='published' AND slug NOT LIKE 'seed-staging-%'"))
	fmt.Printf("WP page publish:        %d\n", count(wp, fmt.Sprintf(
		"SELECT COUNT(*) FROM %sposts WHERE post_type='page' AND post_status='publish'", prefix)))
	fmt.Printf("JuGoBlog page published:%d\n", count(target,
		"SELECT COUNT(*) FROM posts WHERE type='page' AND status='published'"))
	fmt.Printf("WP future:              %d\n", count(wp, fmt.Sprintf(
		"SELECT COUNT(*) FROM %sposts WHERE post_type='post' AND post_status='future'", prefix)))
	fmt.Printf("JuGoBlog scheduled:     %d\n", count(target,
		"SELECT COUNT(*) FROM posts WHERE status='scheduled'"))
	fmt.Printf("WP kategori/tag:        %d/%d\n",
		count(wp, fmt.Sprintf("SELECT COUNT(*) FROM %sterm_taxonomy WHERE taxonomy='category'", prefix)),
		count(wp, fmt.Sprintf("SELECT COUNT(*) FROM %sterm_taxonomy WHERE taxonomy='post_tag'", prefix)))
	fmt.Printf("JuGoBlog kategori/tag:  %d/%d\n",
		count(target, "SELECT COUNT(*) FROM categories"),
		count(target, "SELECT COUNT(*) FROM tags"))
	fmt.Printf("JuGoBlog media:         %d\n", count(target, "SELECT COUNT(*) FROM media"))
	fmt.Printf("JuGoBlog redirects:     %d\n", count(target, "SELECT COUNT(*) FROM redirects"))

	fmt.Println("\n== Sampel URL lama di staging ==")
	rows, err := wp.Query(fmt.Sprintf(
		`SELECT post_name FROM %sposts
		 WHERE post_type='post' AND post_status='publish'
		 ORDER BY post_date DESC LIMIT 10`, prefix))
	if err != nil {
		log.Fatal(err)
	}
	var slugs []string
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		slugs = append(slugs, s)
	}
	rows.Close()
	client := &http.Client{Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ok := 0
	for _, slug := range slugs {
		resp, err := client.Get(staging + "/" + slug + "/")
		if err != nil {
			fmt.Printf("/%s/ ERROR %v\n", slug, err)
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 200000))
		resp.Body.Close()
		hasMeta := strings.Contains(string(body), `name="description"`)
		hasThumb := strings.Contains(string(body), "<img")
		fmt.Printf("/%s/ -> %d meta=%v img=%v\n", slug, resp.StatusCode, hasMeta, hasThumb)
		if resp.StatusCode == 200 {
			ok++
		}
	}
	fmt.Printf("Sampel OK: %d/%d\n", ok, len(slugs))

	resp, err := client.Get(staging + "/sitemap.xml")
	if err == nil {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		fmt.Printf("Sitemap staging: %d, %d URL, sampel pertama ada=%v\n",
			resp.StatusCode, strings.Count(string(body), "<url>"),
			len(slugs) > 0 && strings.Contains(string(body), "/"+slugs[0]+"/"))
	}
}

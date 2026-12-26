package models

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// MediaVariant adalah satu turunan responsif media (kartu #58):
// file WebP selebar Width di samping original, untuk srcset.
type MediaVariant struct {
	Width  int
	Height int
	Path   string // URL publik /uploads/...
	Size   int64
	Format string // webp-lossy / webp-lossless
}

// Srcset membangun atribut srcset dari varian + WebP utama
// (kandidat terbesar, lebar mainWidth = min(lebar asli, 1600)).
// Kosong bila tidak ada kandidat berdescriptor lebar — pemanggil
// (template) fallback ke <picture> lama / original, sehingga
// media lama tanpa varian tetap tampil apa adanya.
func Srcset(variants []MediaVariant, mainPath string, mainWidth int) string {
	seen := map[int]bool{}
	var parts []string
	sorted := append([]MediaVariant(nil), variants...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Width < sorted[j].Width })
	for _, v := range sorted {
		if v.Path == "" || v.Width <= 0 || seen[v.Width] {
			continue
		}
		seen[v.Width] = true
		parts = append(parts, fmt.Sprintf("%s %dw", v.Path, v.Width))
	}
	if mainPath != "" && mainWidth > 0 && !seen[mainWidth] {
		parts = append(parts, fmt.Sprintf("%s %dw", mainPath, mainWidth))
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, ", ")
}

// MainWebPWidth lebar WebP utama satu media: min(lebar asli,
// 1600), 0 bila lebar asli tidak diketahui (media impor lama).
func MainWebPWidth(origWidth int) int {
	if origWidth <= 0 {
		return 0
	}
	if origWidth > 1600 {
		return 1600
	}
	return origWidth
}

// Srcset atribut srcset media ini (varian + WebP utama).
func (m Media) Srcset() string {
	return Srcset(m.Variants, m.WebPPath, MainWebPWidth(m.Width))
}

// FeaturedSrcset atribut srcset featured image artikel.
func (p Post) FeaturedSrcset() string {
	return Srcset(p.FeaturedVariants, p.FeaturedImageWebPURL,
		MainWebPWidth(p.FeaturedImageWidth))
}

// FeaturedPreloadURL kandidat preload featured/hero: varian
// terbesar <=1280, else WebP utama, else original. Kosong bila
// tidak ada featured image.
func (p Post) FeaturedPreloadURL() string {
	best := ""
	bestW := 0
	for _, v := range p.FeaturedVariants {
		if v.Width <= 1280 && v.Width > bestW && v.Path != "" {
			best, bestW = v.Path, v.Width
		}
	}
	if best != "" {
		return best
	}
	if p.FeaturedImageWebPURL != "" {
		return p.FeaturedImageWebPURL
	}
	return p.FeaturedImageURL
}

// parseVariants mengurai GROUP_CONCAT varian dari query post:
// "320:213:/uploads/a-320w.webp,640:427:/uploads/a-640w.webp".
// Path varian selalu lokal hasil slugify (tanpa koma/titik dua),
// jadi format ringkas ini aman.
func parseVariants(raw string) []MediaVariant {
	if raw == "" {
		return nil
	}
	var out []MediaVariant
	for _, part := range strings.Split(raw, ",") {
		f := strings.SplitN(part, ":", 3)
		if len(f) != 3 {
			continue
		}
		w, err1 := strconv.Atoi(f[0])
		h, err2 := strconv.Atoi(f[1])
		if err1 != nil || err2 != nil || w <= 0 || f[2] == "" {
			continue
		}
		out = append(out, MediaVariant{Width: w, Height: h, Path: f[2]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Width < out[j].Width })
	return out
}

// loadVariants mengisi Variants untuk sekumpulan media (satu
// query batch; media tanpa varian dibiarkan kosong).
func (s *Store) loadVariants(ctx context.Context, media []Media) error {
	if s.DB == nil || len(media) == 0 {
		return nil
	}
	ids := make([]any, len(media))
	idx := map[int64]int{}
	for i, m := range media {
		ids[i] = m.ID
		idx[m.ID] = i
	}
	q := `SELECT media_id, width, height, file_path, file_size, format
		FROM media_variants WHERE media_id IN (` +
		strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") +
		`) ORDER BY media_id, width`
	rows, err := s.DB.QueryContext(ctx, q, ids...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var mediaID int64
		var v MediaVariant
		if err := rows.Scan(&mediaID, &v.Width, &v.Height, &v.Path, &v.Size, &v.Format); err != nil {
			return err
		}
		if i, ok := idx[mediaID]; ok {
			media[i].Variants = append(media[i].Variants, v)
		}
	}
	return rows.Err()
}

// insertVariantsTx menulis baris varian di dalam transaksi.
func insertVariantsTx(ctx context.Context, tx *sql.Tx, mediaID int64, variants []MediaVariant) error {
	for _, v := range variants {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO media_variants (media_id, width, height, file_path, file_size, format)
			 VALUES (?,?,?,?,?,?)
			 ON DUPLICATE KEY UPDATE height=VALUES(height),
			   file_path=VALUES(file_path), file_size=VALUES(file_size),
			   format=VALUES(format)`,
			mediaID, v.Width, v.Height, v.Path, v.Size, v.Format); err != nil {
			return err
		}
	}
	return nil
}

// UpdateMediaDerivatives menyimpan hasil (re)generasi turunan
// satu media: webp/thumb/dimensi diperbarui dan baris varian
// diganti total, dalam satu transaksi. File original tidak
// disentuh. Idempoten: menjalankan ulang dengan hasil sama
// menghasilkan keadaan yang sama.
func (s *Store) UpdateMediaDerivatives(ctx context.Context, id int64, webpPath, thumbPath string, width, height int, variants []MediaVariant) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var webpArg, thumbArg, widthArg, heightArg any
	if webpPath != "" {
		webpArg = webpPath
	}
	if thumbPath != "" {
		thumbArg = thumbPath
	}
	if width > 0 {
		widthArg = width
	}
	if height > 0 {
		heightArg = height
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE media SET webp_path=?, thumb_path=?,
		 width=COALESCE(?, width), height=COALESCE(?, height)
		 WHERE id=?`, webpArg, thumbArg, widthArg, heightArg, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// Baris ada tapi nilai sama persis juga RowsAffected=0 di
		// MySQL; bedakan dengan cek keberadaan.
		var exists int
		if err := tx.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM media WHERE id=?", id).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return ErrPostNotFound
		}
	}
	if _, err := tx.ExecContext(ctx,
		"DELETE FROM media_variants WHERE media_id=?", id); err != nil {
		return err
	}
	if err := insertVariantsTx(ctx, tx, id, variants); err != nil {
		return err
	}
	return tx.Commit()
}

// MediaByPaths mencari media dari path yang muncul di isi
// artikel (original, WebP utama, thumbnail, atau varian) untuk
// pengayaan srcset gambar isi (kartu #58). Hasil: map dari path
// yang dicari ke media-nya (dengan Variants terisi). Path yang
// tidak dikenal tidak masuk map — gambarnya dibiarkan apa adanya.
func (s *Store) MediaByPaths(ctx context.Context, paths []string) (map[string]Media, error) {
	out := map[string]Media{}
	if s.DB == nil || len(paths) == 0 {
		return out, nil
	}
	uniq := map[string]bool{}
	var args []any
	for _, p := range paths {
		if p == "" || uniq[p] {
			continue
		}
		uniq[p] = true
		args = append(args, p)
	}
	if len(args) == 0 {
		return out, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")
	// Empat daftar placeholder yang sama (file/webp/thumb/varian).
	allArgs := append(append(append(append([]any{}, args...), args...), args...), args...)
	rows, err := s.DB.QueryContext(ctx,
		"SELECT "+mediaColumns+" FROM media WHERE file_path IN ("+ph+
			") OR webp_path IN ("+ph+") OR thumb_path IN ("+ph+
			") OR id IN (SELECT media_id FROM media_variants WHERE file_path IN ("+ph+"))",
		allArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []Media
	for rows.Next() {
		m, err := scanMedia(rows)
		if err != nil {
			return nil, err
		}
		found = append(found, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.loadVariants(ctx, found); err != nil {
		return nil, err
	}
	for _, m := range found {
		for _, p := range append([]string{m.FilePath, m.WebPPath, m.ThumbPath},
			variantPaths(m.Variants)...) {
			if uniq[p] {
				out[p] = m
			}
		}
	}
	return out, nil
}

func variantPaths(variants []MediaVariant) []string {
	out := make([]string, 0, len(variants))
	for _, v := range variants {
		out = append(out, v.Path)
	}
	return out
}

// MediaRegenItem hasil regenerasi satu media untuk laporan (kartu #58).
type MediaRegenItem struct {
	MediaID      int64
	FileName     string
	OriginalSize int64
	MainSize     int64 // WebP utama sesudah regenerasi
	CardSize     int64 // varian 640 sesudah regenerasi (0 bila tak ada)
	VariantCount int
	Skipped      string // alasan dilewati; kosong = berhasil
}

// SavedPct persen hemat WebP utama vs original (0 bila tak ada data).
func (it MediaRegenItem) SavedPct() float64 {
	if it.OriginalSize <= 0 || it.MainSize <= 0 {
		return 0
	}
	return 100 * (1 - float64(it.MainSize)/float64(it.OriginalSize))
}

// MediaRegenReport laporan satu klik regenerasi varian media lama (kartu #58).
type MediaRegenReport struct {
	Items         []MediaRegenItem
	Processed     int
	Skipped       int
	OriginalBytes int64
	MainBytes     int64
	CardBytes     int64 // total varian 640 media yang punya
	CardOriginal  int64 // total original media yang punya varian 640
}

// SavedPct persen hemat total WebP utama vs original.
func (r MediaRegenReport) SavedPct() float64 {
	if r.OriginalBytes <= 0 {
		return 0
	}
	return 100 * (1 - float64(r.MainBytes)/float64(r.OriginalBytes))
}

// CardSavedPct persen hemat total varian 640 (kartu) vs original.
func (r MediaRegenReport) CardSavedPct() float64 {
	if r.CardOriginal <= 0 {
		return 0
	}
	return 100 * (1 - float64(r.CardBytes)/float64(r.CardOriginal))
}

// OriginalKB/MainKB/CardKB untuk template (KB satu desimal).
func (r MediaRegenReport) OriginalKB() float64 { return float64(r.OriginalBytes) / 1024 }
func (r MediaRegenReport) MainKB() float64     { return float64(r.MainBytes) / 1024 }
func (r MediaRegenReport) CardKB() float64     { return float64(r.CardBytes) / 1024 }
func (it MediaRegenItem) OriginalKB() float64  { return float64(it.OriginalSize) / 1024 }
func (it MediaRegenItem) MainKB() float64      { return float64(it.MainSize) / 1024 }

package models

// Wawasan pencarian pembaca (kartu #67): pencatatan kata kunci
// pencarian publik teragregasi per host+bahasa+kata kunci
// ternormalisasi, laporan teratas + hasil-kosong, dan retensi.
//
// Privasi: IP mentah dan user agent tidak pernah disimpan; yang
// disimpan hanya kata kunci + hitungan agregat. Kata kunci yang
// mirip data sensitif dibuang sebelum dicatat (NormalizeSearch-
// Keyword): mirip email, URL, token panjang, deretan angka
// panjang (nomor HP/OTP/nomor akun/kartu), dan query terlalu
// panjang. Halaman admin + tombol buat draft ada di controllers.

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// SearchInsight satu baris agregat kata kunci pencarian.
type SearchInsight struct {
	ID           int64
	Host         string
	Language     string // id | en
	Keyword      string // ternormalisasi: huruf kecil, spasi rapi
	Searches     int64  // jumlah pencarian tercatat
	ZeroSearches int64  // berapa kali hasilnya kosong
	TotalResults int64  // jumlah semua hasil (untuk rata-rata)
	LastResults  int    // jumlah hasil pencarian terakhir
	DraftPostID  int64  // draft yang dibuat dari kata kunci ini; 0 = belum
	FirstSeen    time.Time
	LastSeen     time.Time
}

// AvgResults rata-rata jumlah hasil per pencarian (1 desimal di UI).
func (s SearchInsight) AvgResults() float64 {
	if s.Searches <= 0 {
		return 0
	}
	return float64(s.TotalResults) / float64(s.Searches)
}

const (
	// Batas kata kunci yang dicatat: cukup untuk frasa pencarian
	// wajar, membuang tempelan teks/token panjang.
	searchKeywordMinRunes = 2
	searchKeywordMaxRunes = 80
	// Token tunggal sepanjang ini hampir pasti token/hash, bukan
	// kata bahasa manusia.
	searchKeywordMaxTokenRunes = 24
	// Deretan angka beruntun sepanjang ini mirip nomor HP/OTP/
	// nomor akun; total angka sebanyak ini mirip nomor kartu.
	searchKeywordMaxDigitRun   = 7
	searchKeywordMaxDigitTotal = 12
)

// NormalizeSearchKeyword merapikan kata kunci (huruf kecil, spasi
// tunggal) dan memutuskan layak dicatat. ok=false berarti buang:
// kosong/terlalu pendek, terlalu panjang, mirip email/URL/token/
// nomor panjang, atau tanpa huruf/angka sama sekali.
func NormalizeSearchKeyword(raw string) (keyword string, ok bool) {
	keyword = strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(raw))), " ")
	n := utf8.RuneCountInString(keyword)
	if n < searchKeywordMinRunes || n > searchKeywordMaxRunes {
		return "", false
	}
	// Mirip email atau URL: bukan kata kunci artikel.
	if strings.ContainsAny(keyword, "@\\") ||
		strings.Contains(keyword, "://") ||
		strings.HasPrefix(keyword, "www.") ||
		strings.Contains(keyword, " www.") {
		return "", false
	}
	hasAlnum := false
	digitRun, digitTotal := 0, 0
	for _, r := range keyword {
		switch {
		case unicode.IsDigit(r):
			hasAlnum = true
			digitRun++
			digitTotal++
			if digitRun >= searchKeywordMaxDigitRun || digitTotal >= searchKeywordMaxDigitTotal {
				return "", false
			}
		case unicode.IsLetter(r):
			hasAlnum = true
			digitRun = 0
		default:
			digitRun = 0
			if unicode.IsControl(r) {
				return "", false
			}
		}
	}
	if !hasAlnum {
		return "", false
	}
	// Token tunggal sangat panjang / mirip token acak (campuran
	// huruf+angka panjang tanpa spasi) dibuang.
	for _, tok := range strings.Fields(keyword) {
		tr := utf8.RuneCountInString(tok)
		if tr > searchKeywordMaxTokenRunes {
			return "", false
		}
		if tr >= 16 {
			letters, digits := 0, 0
			for _, r := range tok {
				switch {
				case unicode.IsLetter(r):
					letters++
				case unicode.IsDigit(r):
					digits++
				}
			}
			if letters > 0 && digits >= 4 {
				return "", false
			}
		}
	}
	return keyword, true
}

// RecordSearchQuery mencatat satu pencarian publik: baris
// host+bahasa+kata kunci yang sama ditambah hitungannya (bukan
// baris baru). Mengembalikan false bila kata kunci dibuang
// (sensitif/terlalu panjang) atau database tidak ada.
// Best-effort: pemanggil mengabaikan error agar halaman pencarian
// tetap tampil walau pencatatan gagal.
func (s *Store) RecordSearchQuery(ctx context.Context, host, lang, rawKeyword string, resultCount int) (bool, error) {
	if s.DB == nil {
		return false, nil
	}
	keyword, ok := NormalizeSearchKeyword(rawKeyword)
	if !ok {
		return false, nil
	}
	if resultCount < 0 {
		resultCount = 0
	}
	lang = NormalizeLanguage(lang)
	host = strings.ToLower(strings.TrimSpace(host))
	if len(host) > 191 {
		host = host[:191]
	}
	zero := 0
	if resultCount == 0 {
		zero = 1
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO search_queries
		  (host, language, keyword, keyword_hash, searches,
		   zero_searches, total_results, last_results)
		VALUES (?,?,?,?,1,?,?,?)
		ON DUPLICATE KEY UPDATE
		  searches = searches + 1,
		  zero_searches = zero_searches + VALUES(zero_searches),
		  total_results = total_results + VALUES(total_results),
		  last_results = VALUES(last_results),
		  last_seen = CURRENT_TIMESTAMP`,
		host, lang, keyword, hashKey(host, lang, keyword),
		zero, resultCount, resultCount)
	return err == nil, err
}

const searchInsightColumns = `id, host, language, keyword, searches,
	zero_searches, total_results, last_results,
	COALESCE(draft_post_id,0), first_seen, last_seen`

func scanSearchInsight(rows interface{ Scan(...any) error }) (SearchInsight, error) {
	var q SearchInsight
	err := rows.Scan(&q.ID, &q.Host, &q.Language, &q.Keyword, &q.Searches,
		&q.ZeroSearches, &q.TotalResults, &q.LastResults, &q.DraftPostID,
		&q.FirstSeen, &q.LastSeen)
	return q, err
}

// ListSearchInsights laporan kata kunci teratas (pencarian
// terbanyak, lalu terbaru). lang "" = semua bahasa; days >0 =
// hanya yang terakhir dicari dalam rentang itu; zeroOnly = hanya
// yang hasil terakhirnya kosong (celah konten). limit <=0 = 50.
func (s *Store) ListSearchInsights(ctx context.Context, lang string, days int, zeroOnly bool, limit int) ([]SearchInsight, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	query := "SELECT " + searchInsightColumns + " FROM search_queries WHERE 1=1"
	var args []any
	if lang == "id" || lang == "en" {
		query += " AND language=?"
		args = append(args, lang)
	}
	if days > 0 {
		query += " AND last_seen >= NOW() - INTERVAL ? DAY"
		args = append(args, days)
	}
	if zeroOnly {
		query += " AND last_results=0"
	}
	query += " ORDER BY searches DESC, last_seen DESC LIMIT ?"
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SearchInsight
	for rows.Next() {
		q, err := scanSearchInsight(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

// GetSearchInsight satu baris agregat by id.
func (s *Store) GetSearchInsight(ctx context.Context, id int64) (SearchInsight, error) {
	if err := s.requireDB(); err != nil {
		return SearchInsight{}, err
	}
	q, err := scanSearchInsight(s.DB.QueryRowContext(ctx,
		"SELECT "+searchInsightColumns+" FROM search_queries WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return SearchInsight{}, ErrPostNotFound
	}
	return q, err
}

// SearchInsightSummary angka ringkasan halaman admin.
type SearchInsightSummary struct {
	Keywords     int   // kata kunci unik tercatat
	Searches     int64 // total pencarian tercatat
	ZeroKeywords int   // kata kunci yang hasil terakhirnya kosong
	ZeroSearches int64 // total pencarian berujung kosong
}

// SearchInsightCounts ringkasan mengikuti filter bahasa/periode
// yang sama dengan laporan (lang "" = semua, days 0 = semua).
func (s *Store) SearchInsightCounts(ctx context.Context, lang string, days int) (SearchInsightSummary, error) {
	var sum SearchInsightSummary
	if err := s.requireDB(); err != nil {
		return sum, err
	}
	query := `SELECT COUNT(*), COALESCE(SUM(searches),0),
		COALESCE(SUM(last_results=0),0), COALESCE(SUM(zero_searches),0)
		FROM search_queries WHERE 1=1`
	var args []any
	if lang == "id" || lang == "en" {
		query += " AND language=?"
		args = append(args, lang)
	}
	if days > 0 {
		query += " AND last_seen >= NOW() - INTERVAL ? DAY"
		args = append(args, days)
	}
	err := s.DB.QueryRowContext(ctx, query, args...).Scan(
		&sum.Keywords, &sum.Searches, &sum.ZeroKeywords, &sum.ZeroSearches)
	return sum, err
}

// MarkSearchInsightDraft menautkan draft yang dibuat dari kata
// kunci ini, supaya klik berikutnya membuka draft yang sama
// (anti duplikat) bukan membuat draft baru.
func (s *Store) MarkSearchInsightDraft(ctx context.Context, id, postID int64) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx,
		"UPDATE search_queries SET draft_post_id=? WHERE id=?", postID, id)
	return err
}

// DeleteSearchInsight menghapus satu baris agregat (permintaan
// admin). Mengembalikan jumlah baris terhapus.
func (s *Store) DeleteSearchInsight(ctx context.Context, id int64) (int64, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	res, err := s.DB.ExecContext(ctx, "DELETE FROM search_queries WHERE id=?", id)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// PurgeSearchInsights menghapus baris yang terakhir dicari lebih
// lama dari retensi hari (dipanggil ticker berkala + tombol
// admin). days <=0 tidak menghapus apa pun.
func (s *Store) PurgeSearchInsights(ctx context.Context, days int) (int64, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	if days <= 0 {
		return 0, nil
	}
	res, err := s.DB.ExecContext(ctx,
		"DELETE FROM search_queries WHERE last_seen < NOW() - INTERVAL ? DAY", days)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ClearSearchInsights menghapus semua data wawasan pencarian
// (tombol purge total admin).
func (s *Store) ClearSearchInsights(ctx context.Context) (int64, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	res, err := s.DB.ExecContext(ctx, "DELETE FROM search_queries")
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

package models

// Manajer tautan afiliasi (kartu #68): daftar tautan shortlink
// /go/{slug}/ yang dikelola admin, klik teragregasi per hari
// tanpa IP mentah, dan status pemeriksaan terakhir dari monitor
// broken link (#62).
//
// KEBIJAKAN: fitur DEFAULT OFF TOTAL. Setting affiliate_enabled
// tidak ditanam migration; hanya nilai persis "1" yang berarti
// aktif (controllers.affiliateEnabled, fail-closed). Selama mati
// shortlink 404 dan tautan afiliasi tidak tampil publik.
//
// Validasi URL tujuan ketat: hanya https ber-host publik, tanpa
// userinfo (kredensial di URL), tanpa skema javascript:/data:/
// http:, tanpa host localhost/privat. Redirect shortlink adalah
// 302 (bukan 301) supaya tujuan bisa diubah/dimatikan kapan pun.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// AffiliateLink satu tautan afiliasi terdaftar.
type AffiliateLink struct {
	ID          int64
	Slug        string // segmen shortlink /go/{slug}/
	TargetURL   string // URL tujuan https
	Label       string // nama tampilan internal + teks sisip editor
	Note        string // catatan internal admin
	IsActive    bool   // aktif per tautan (di luar toggle fitur)
	ClicksTotal int64  // agregat semua hari
	ClicksToday int64  // agregat hari ini (Asia/Jakarta)
	CheckResult string // "" | ok | broken | unknown
	CheckStatus int    // kode HTTP cek terakhir (0 = belum/tidak ada)
	CheckDetail string
	LastChecked time.Time // nol = belum pernah diperiksa
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// ShortPath path shortlink publik tautan ini.
func (l AffiliateLink) ShortPath() string { return "/go/" + l.Slug + "/" }

var affiliateSlugRe = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,78}[a-z0-9])?$`)

// ValidateAffiliateSlug slug shortlink: huruf kecil/angka/strip,
// 1–80 karakter, tidak diawali/diakiri strip.
func ValidateAffiliateSlug(slug string) error {
	if !affiliateSlugRe.MatchString(slug) {
		return errors.New("slug shortlink harus huruf kecil, angka, atau strip (1–80 karakter, tidak diawali/diakiri strip)")
	}
	return nil
}

// ValidateAffiliateTargetURL URL tujuan wajib https ber-host
// publik. Menolak javascript:/data:/http:/protocol-relative,
// userinfo, spasi/kontrol, host localhost/.local/.internal, dan
// IP literal non-publik (loopback/privat/link-local/metadata).
func ValidateAffiliateTargetURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return errors.New("URL tujuan wajib diisi")
	}
	if len(raw) > 2000 {
		return errors.New("URL tujuan terlalu panjang (maks 2000 karakter)")
	}
	for _, r := range raw {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return errors.New("URL tujuan tidak boleh mengandung spasi atau karakter kontrol")
		}
	}
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("URL tujuan tidak valid")
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return errors.New("URL tujuan wajib https (skema lain, termasuk http/javascript/data, ditolak)")
	}
	if u.User != nil {
		return errors.New("URL tujuan tidak boleh mengandung kredensial (userinfo)")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return errors.New("URL tujuan wajib punya host")
	}
	if port := u.Port(); port != "" && port != "443" {
		return errors.New("URL tujuan hanya boleh port 443")
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return errors.New("URL tujuan tidak boleh host lokal/internal")
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
			ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
			return errors.New("URL tujuan tidak boleh alamat IP non-publik")
		}
		return nil
	}
	// Nama host: label alfanumerik/strip dipisah titik, minimal
	// satu titik (domain publik), TLD bukan angka murni.
	if !strings.Contains(host, ".") {
		return errors.New("URL tujuan wajib domain publik (mengandung titik)")
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 ||
			strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return errors.New("nama host URL tujuan tidak valid")
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return errors.New("nama host URL tujuan tidak valid")
			}
		}
	}
	return nil
}

// validateAffiliateLink validasi + normalisasi satu tautan
// sebelum simpan (slug/label/catatan dipangkas).
func validateAffiliateLink(l *AffiliateLink) error {
	l.Slug = strings.ToLower(strings.TrimSpace(l.Slug))
	l.TargetURL = strings.TrimSpace(l.TargetURL)
	l.Label = strings.TrimSpace(l.Label)
	l.Note = strings.TrimSpace(l.Note)
	if err := ValidateAffiliateSlug(l.Slug); err != nil {
		return err
	}
	if err := ValidateAffiliateTargetURL(l.TargetURL); err != nil {
		return err
	}
	if len([]rune(l.Label)) > 255 {
		return errors.New("label maks 255 karakter")
	}
	if len([]rune(l.Note)) > 500 {
		return errors.New("catatan maks 500 karakter")
	}
	if l.Label == "" {
		l.Label = l.Slug
	}
	return nil
}

const affiliateLinkColumns = `l.id, l.slug, l.target_url, l.label, l.note,
	l.is_active, l.check_result, l.check_status, l.check_detail,
	l.last_checked, l.created_at, l.updated_at,
	COALESCE(SUM(c.clicks),0),
	COALESCE(SUM(CASE WHEN c.click_day = ? THEN c.clicks ELSE 0 END),0)`

func scanAffiliateLink(rows interface{ Scan(...any) error }) (AffiliateLink, error) {
	var l AffiliateLink
	var active int
	var lastChecked sql.NullTime
	err := rows.Scan(&l.ID, &l.Slug, &l.TargetURL, &l.Label, &l.Note,
		&active, &l.CheckResult, &l.CheckStatus, &l.CheckDetail,
		&lastChecked, &l.CreatedAt, &l.UpdatedAt,
		&l.ClicksTotal, &l.ClicksToday)
	l.IsActive = active != 0
	if lastChecked.Valid {
		l.LastChecked = lastChecked.Time
	}
	return l, err
}

// affiliateToday tanggal hari ini Asia/Jakarta (YYYY-MM-DD),
// batas agregat klik harian.
func affiliateToday() string {
	return time.Now().In(Jakarta).Format("2006-01-02")
}

// ListAffiliateLinks semua tautan + klik total/hari ini, urut slug.
func (s *Store) ListAffiliateLinks(ctx context.Context) ([]AffiliateLink, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+affiliateLinkColumns+`
		FROM affiliate_links l
		LEFT JOIN affiliate_clicks c ON c.link_id = l.id
		GROUP BY l.id ORDER BY l.slug`, affiliateToday())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AffiliateLink
	for rows.Next() {
		l, err := scanAffiliateLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// GetAffiliateLink satu tautan berdasarkan id.
func (s *Store) GetAffiliateLink(ctx context.Context, id int64) (AffiliateLink, error) {
	if err := s.requireDB(); err != nil {
		return AffiliateLink{}, err
	}
	row := s.DB.QueryRowContext(ctx, `SELECT `+affiliateLinkColumns+`
		FROM affiliate_links l
		LEFT JOIN affiliate_clicks c ON c.link_id = l.id
		WHERE l.id = ? GROUP BY l.id`, affiliateToday(), id)
	l, err := scanAffiliateLink(row)
	if errors.Is(err, sql.ErrNoRows) {
		return AffiliateLink{}, ErrPostNotFound
	}
	return l, err
}

// AffiliateLinkBySlug tautan berdasarkan slug shortlink (jalur
// redirect publik; pemanggil wajib mengecek toggle fitur +
// IsActive sebelum redirect).
func (s *Store) AffiliateLinkBySlug(ctx context.Context, slug string) (AffiliateLink, error) {
	if err := s.requireDB(); err != nil {
		return AffiliateLink{}, err
	}
	row := s.DB.QueryRowContext(ctx, `SELECT `+affiliateLinkColumns+`
		FROM affiliate_links l
		LEFT JOIN affiliate_clicks c ON c.link_id = l.id
		WHERE l.slug = ? GROUP BY l.id`, affiliateToday(), slug)
	l, err := scanAffiliateLink(row)
	if errors.Is(err, sql.ErrNoRows) {
		return AffiliateLink{}, ErrPostNotFound
	}
	return l, err
}

// CreateAffiliateLink tambah tautan baru; slug duplikat ditolak
// dengan pesan jelas.
func (s *Store) CreateAffiliateLink(ctx context.Context, l AffiliateLink) (int64, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	if err := validateAffiliateLink(&l); err != nil {
		return 0, err
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO affiliate_links
		(slug, target_url, label, note, is_active) VALUES (?,?,?,?,?)`,
		l.Slug, l.TargetURL, l.Label, l.Note, boolToInt(l.IsActive))
	if err != nil {
		if isDuplicateKey(err) {
			return 0, fmt.Errorf("slug shortlink %q sudah dipakai tautan lain", l.Slug)
		}
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateAffiliateLink ubah tautan; mengubah URL tujuan mereset
// status pemeriksaan (tujuan baru belum diperiksa).
func (s *Store) UpdateAffiliateLink(ctx context.Context, l AffiliateLink) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	if err := validateAffiliateLink(&l); err != nil {
		return err
	}
	existing, err := s.GetAffiliateLink(ctx, l.ID)
	if err != nil {
		return err
	}
	resetCheck := existing.TargetURL != l.TargetURL
	_, err = s.DB.ExecContext(ctx, `UPDATE affiliate_links SET
		slug=?, target_url=?, label=?, note=?, is_active=?,
		check_result=IF(?,'',check_result),
		check_status=IF(?,0,check_status),
		check_detail=IF(?,'',check_detail),
		last_checked=IF(?,NULL,last_checked)
		WHERE id=?`,
		l.Slug, l.TargetURL, l.Label, l.Note, boolToInt(l.IsActive),
		resetCheck, resetCheck, resetCheck, resetCheck, l.ID)
	if err != nil && isDuplicateKey(err) {
		return fmt.Errorf("slug shortlink %q sudah dipakai tautan lain", l.Slug)
	}
	return err
}

// SetAffiliateLinkActive aktif/nonaktif per tautan.
func (s *Store) SetAffiliateLinkActive(ctx context.Context, id int64, active bool) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx,
		`UPDATE affiliate_links SET is_active=? WHERE id=?`, boolToInt(active), id)
	return err
}

// DeleteAffiliateLink hapus tautan (klik ikut terhapus cascade).
func (s *Store) DeleteAffiliateLink(ctx context.Context, id int64) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM affiliate_links WHERE id=?`, id)
	return err
}

// RecordAffiliateClick tambah satu klik agregat hari ini
// (Asia/Jakarta). Tanpa IP/UA: hanya link_id + tanggal + hitungan.
func (s *Store) RecordAffiliateClick(ctx context.Context, linkID int64) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO affiliate_clicks
		(link_id, click_day, clicks) VALUES (?, ?, 1)
		ON DUPLICATE KEY UPDATE clicks = clicks + 1`,
		linkID, affiliateToday())
	return err
}

// ActiveAffiliateSlugs himpunan slug tautan aktif (untuk render
// publik: hanya slug ini yang boleh tampil sebagai tautan saat
// fitur menyala).
func (s *Store) ActiveAffiliateSlugs(ctx context.Context) (map[string]bool, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx,
		`SELECT slug FROM affiliate_links WHERE is_active=1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			return nil, err
		}
		out[slug] = true
	}
	return out, rows.Err()
}

// UpdateAffiliateCheck simpan hasil pemeriksaan URL tujuan dari
// monitor broken link (result ok/broken/unknown).
func (s *Store) UpdateAffiliateCheck(ctx context.Context, id int64, result string, status int, detail string) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	switch result {
	case "ok", "broken", "unknown":
	default:
		result = "unknown"
	}
	if len([]rune(detail)) > 255 {
		detail = string([]rune(detail)[:255])
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE affiliate_links SET
		check_result=?, check_status=?, check_detail=?,
		last_checked=CURRENT_TIMESTAMP WHERE id=?`,
		result, status, detail, id)
	return err
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// isDuplicateKey true untuk error kunci unik MySQL/MariaDB (1062).
func isDuplicateKey(err error) bool {
	return err != nil && strings.Contains(err.Error(), "1062")
}

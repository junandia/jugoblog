package models

// Akses data keamanan: 2FA TOTP, kode pemulihan, challenge login,
// dan audit log (migration 0005). Secret/kode asli tidak pernah
// dicatat ke log oleh lapisan ini.

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// TOTPState keadaan 2FA satu user. Secret hanya terisi bila aktif;
// PendingSecret adalah secret yang sedang disiapkan dan belum aktif.
type TOTPState struct {
	Secret           string
	EnabledAt        time.Time
	PendingSecret    string
	PendingExpiresAt time.Time
	LastCounter      int64 // -1 bila belum pernah ada kode terpakai
}

// Enabled true bila 2FA aktif (secret tersimpan + waktu aktivasi).
func (t TOTPState) Enabled() bool {
	return t.Secret != "" && !t.EnabledAt.IsZero()
}

// PendingValid true bila ada secret pending yang belum kedaluwarsa.
func (t TOTPState) PendingValid(now time.Time) bool {
	return t.PendingSecret != "" && now.Before(t.PendingExpiresAt)
}

func (s *Store) TOTPState(ctx context.Context, userID int64) (TOTPState, error) {
	if err := s.requireDB(); err != nil {
		return TOTPState{}, err
	}
	var st TOTPState
	var secret, pending sql.NullString
	var enabledAt, pendingExp sql.NullTime
	var lastCounter sql.NullInt64
	err := s.DB.QueryRowContext(ctx,
		`SELECT totp_secret, totp_enabled_at, totp_pending_secret,
		        totp_pending_expires_at, totp_last_counter
		 FROM users WHERE id=?`, userID).
		Scan(&secret, &enabledAt, &pending, &pendingExp, &lastCounter)
	if errors.Is(err, sql.ErrNoRows) {
		return TOTPState{}, ErrPostNotFound
	}
	if err != nil {
		return TOTPState{}, err
	}
	st.Secret = secret.String
	st.PendingSecret = pending.String
	if enabledAt.Valid {
		st.EnabledAt = enabledAt.Time
	}
	if pendingExp.Valid {
		st.PendingExpiresAt = pendingExp.Time
	}
	st.LastCounter = -1
	if lastCounter.Valid {
		st.LastCounter = lastCounter.Int64
	}
	return st, nil
}

// SetTOTPPending menyimpan secret pending (belum aktif) dengan
// kedaluwarsa; menggantikan pending sebelumnya.
func (s *Store) SetTOTPPending(ctx context.Context, userID int64, secret string, expires time.Time) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx,
		"UPDATE users SET totp_pending_secret=?, totp_pending_expires_at=? WHERE id=?",
		secret, expires, userID)
	return err
}

// ClearTOTPPending membatalkan penyiapan 2FA.
func (s *Store) ClearTOTPPending(ctx context.Context, userID int64) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx,
		"UPDATE users SET totp_pending_secret=NULL, totp_pending_expires_at=NULL WHERE id=?",
		userID)
	return err
}

// EnableTOTP mengaktifkan 2FA dari secret pending yang sudah
// terverifikasi: secret dipindah, pending dibersihkan, dan hash kode
// pemulihan diganti seluruhnya, dalam satu transaksi.
func (s *Store) EnableTOTP(ctx context.Context, userID int64, secret string, recoveryHashes []string) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		`UPDATE users SET totp_secret=?, totp_enabled_at=?,
		   totp_pending_secret=NULL, totp_pending_expires_at=NULL,
		   totp_last_counter=NULL
		 WHERE id=?`, secret, s.now(), userID); err != nil {
		return err
	}
	if err := replaceRecoveryCodesTx(ctx, tx, userID, recoveryHashes); err != nil {
		return err
	}
	return tx.Commit()
}

// DisableTOTP mematikan 2FA: secret, kode pemulihan, dan challenge
// login user dihapus seluruhnya.
func (s *Store) DisableTOTP(ctx context.Context, userID int64) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		`UPDATE users SET totp_secret=NULL, totp_enabled_at=NULL,
		   totp_pending_secret=NULL, totp_pending_expires_at=NULL,
		   totp_last_counter=NULL
		 WHERE id=?`, userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		"DELETE FROM totp_recovery_codes WHERE user_id=?", userID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		"DELETE FROM login_challenges WHERE user_id=?", userID); err != nil {
		return err
	}
	return tx.Commit()
}

func replaceRecoveryCodesTx(ctx context.Context, tx *sql.Tx, userID int64, hashes []string) error {
	if _, err := tx.ExecContext(ctx,
		"DELETE FROM totp_recovery_codes WHERE user_id=?", userID); err != nil {
		return err
	}
	for _, h := range hashes {
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO totp_recovery_codes (user_id, code_hash) VALUES (?,?)",
			userID, h); err != nil {
			return err
		}
	}
	return nil
}

// ReplaceRecoveryCodes mengganti seluruh kode pemulihan (regenerasi);
// kode lama langsung tidak berlaku.
func (s *Store) ReplaceRecoveryCodes(ctx context.Context, userID int64, hashes []string) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := replaceRecoveryCodesTx(ctx, tx, userID, hashes); err != nil {
		return err
	}
	return tx.Commit()
}

// RecoveryCodesRemaining jumlah kode pemulihan yang belum terpakai.
func (s *Store) RecoveryCodesRemaining(ctx context.Context, userID int64) (int, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	var n int
	err := s.DB.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM totp_recovery_codes WHERE user_id=? AND used_at IS NULL",
		userID).Scan(&n)
	return n, err
}

// ConsumeRecoveryCode menandai satu kode pemulihan terpakai secara
// atomik. False bila hash tidak dikenal atau sudah pernah dipakai.
func (s *Store) ConsumeRecoveryCode(ctx context.Context, userID int64, codeHash string) (bool, error) {
	if err := s.requireDB(); err != nil {
		return false, err
	}
	res, err := s.DB.ExecContext(ctx,
		`UPDATE totp_recovery_codes SET used_at=?
		 WHERE user_id=? AND code_hash=? AND used_at IS NULL`,
		s.now(), userID, codeHash)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// ClaimTOTPCounter mencatat counter TOTP yang baru terpakai dan
// menolak replay: hanya berhasil bila counter lebih besar dari yang
// terakhir tercatat. Atomik lewat syarat WHERE.
func (s *Store) ClaimTOTPCounter(ctx context.Context, userID int64, counter uint64) (bool, error) {
	if err := s.requireDB(); err != nil {
		return false, err
	}
	res, err := s.DB.ExecContext(ctx,
		`UPDATE users SET totp_last_counter=?
		 WHERE id=? AND (totp_last_counter IS NULL OR totp_last_counter < ?)`,
		int64(counter), userID, int64(counter))
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// --- Challenge login tahap kedua ------------------------------------

// LoginChallenge adalah penantian kode 2FA setelah password benar.
type LoginChallenge struct {
	UserID    int64
	ExpiresAt time.Time
	Attempts  int
}

// CreateLoginChallenge menyimpan hash token challenge. Challenge lama
// user yang sama dihapus supaya hanya satu yang hidup.
func (s *Store) CreateLoginChallenge(ctx context.Context, idHash string, userID int64, expires time.Time) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(ctx,
		"DELETE FROM login_challenges WHERE user_id=? OR expires_at<=?",
		userID, s.now()); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx,
		"INSERT INTO login_challenges (id, user_id, expires_at) VALUES (?,?,?)",
		idHash, userID, expires)
	return err
}

func (s *Store) LoginChallengeByHash(ctx context.Context, idHash string) (LoginChallenge, error) {
	if err := s.requireDB(); err != nil {
		return LoginChallenge{}, err
	}
	var c LoginChallenge
	err := s.DB.QueryRowContext(ctx,
		"SELECT user_id, expires_at, attempts FROM login_challenges WHERE id=?",
		idHash).Scan(&c.UserID, &c.ExpiresAt, &c.Attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return LoginChallenge{}, ErrPostNotFound
	}
	return c, err
}

// IncrementChallengeAttempts menambah hitungan kode salah dan
// mengembalikan nilai barunya.
func (s *Store) IncrementChallengeAttempts(ctx context.Context, idHash string) (int, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	if _, err := s.DB.ExecContext(ctx,
		"UPDATE login_challenges SET attempts=attempts+1 WHERE id=?", idHash); err != nil {
		return 0, err
	}
	var n int
	err := s.DB.QueryRowContext(ctx,
		"SELECT attempts FROM login_challenges WHERE id=?", idHash).Scan(&n)
	return n, err
}

func (s *Store) DeleteLoginChallenge(ctx context.Context, idHash string) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx,
		"DELETE FROM login_challenges WHERE id=?", idHash)
	return err
}

// UserByID mengambil user lengkap (termasuk hash password) by id,
// untuk alur challenge 2FA dan verifikasi password ulang.
func (s *Store) UserByID(ctx context.Context, id int64) (User, error) {
	if err := s.requireDB(); err != nil {
		return User{}, err
	}
	var u User
	var enabledAt, lastLogin sql.NullTime
	var active int
	err := s.DB.QueryRowContext(ctx,
		`SELECT u.id, u.username, u.email, u.password_hash, u.display_name, u.slug,
		        COALESCE(u.bio,''), u.role, u.totp_enabled_at, u.is_active, u.last_login_at, `+
			authorProfileColumns+`
		 FROM users u LEFT JOIN media am ON am.id = u.avatar_media_id
		 WHERE u.id=?`, id).
		Scan(append([]any{&u.ID, &u.Username, &u.Email, &u.PasswordHash, &u.DisplayName,
			&u.Slug, &u.Bio, &u.Role, &enabledAt, &active, &lastLogin},
			profileScanDests(&u)...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrPostNotFound
	}
	u.IsActive = active != 0
	if enabledAt.Valid {
		u.TOTPEnabledAt = enabledAt.Time
	}
	if lastLogin.Valid {
		u.LastLoginAt = lastLogin.Time
	}
	return u, err
}

// --- Audit log --------------------------------------------------------

// AuditEntry satu baris audit log.
type AuditEntry struct {
	ID          int64
	UserID      int64 // 0 bila user sudah dihapus / anonim
	Username    string
	Action      string
	ObjectType  string
	ObjectID    int64 // 0 bila tidak ada objek
	ObjectLabel string
	IPAddress   string
	Details     string
	CreatedAt   time.Time
}

// InsertAudit mencatat satu kejadian. Pemanggil (helper controller)
// menelan errornya supaya audit tidak menggagalkan aksi utama.
func (s *Store) InsertAudit(ctx context.Context, e AuditEntry) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	var userID, objectID any
	if e.UserID > 0 {
		userID = e.UserID
	}
	if e.ObjectID > 0 {
		objectID = e.ObjectID
	}
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO audit_logs
		   (user_id, username, action, object_type, object_id,
		    object_label, ip_address, details)
		 VALUES (?,?,?,?,?,?,?,?)`,
		userID, e.Username, e.Action, e.ObjectType, objectID,
		e.ObjectLabel, e.IPAddress, e.Details)
	return err
}

// ListAudit mengambil audit log terbaru dulu dengan filter aksi dan
// pencarian username/objek/detail. Mengembalikan baris + total cocok.
func (s *Store) ListAudit(ctx context.Context, action, query string, limit, offset int) ([]AuditEntry, int, error) {
	if err := s.requireDB(); err != nil {
		return nil, 0, err
	}
	if limit <= 0 {
		limit = 50
	}
	where := []string{"1=1"}
	var args []any
	if action != "" {
		where = append(where, "action=?")
		args = append(args, action)
	}
	if query != "" {
		like := "%" + escapeLike(query) + "%"
		where = append(where,
			`(username LIKE ? ESCAPE '\\' OR object_label LIKE ? ESCAPE '\\'
			  OR object_type LIKE ? ESCAPE '\\' OR details LIKE ? ESCAPE '\\')`)
		args = append(args, like, like, like, like)
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.DB.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM audit_logs WHERE "+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.DB.QueryContext(ctx,
		`SELECT id, COALESCE(user_id,0), username, action, object_type,
		        COALESCE(object_id,0), object_label, ip_address, details, created_at
		 FROM audit_logs WHERE `+cond+`
		 ORDER BY id DESC LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.ID, &e.UserID, &e.Username, &e.Action,
			&e.ObjectType, &e.ObjectID, &e.ObjectLabel, &e.IPAddress,
			&e.Details, &e.CreatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, e)
	}
	return out, total, rows.Err()
}

// AuditActions daftar aksi yang pernah tercatat, untuk filter.
func (s *Store) AuditActions(ctx context.Context) ([]string, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx,
		"SELECT DISTINCT action FROM audit_logs ORDER BY action")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

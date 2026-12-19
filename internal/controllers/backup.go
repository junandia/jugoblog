package controllers

// Backup otomatis ke object storage + restore 1 klik (kartu #35).
// Konfigurasi lewat environment server (BACKUP_S3_* +
// BACKUP_ENCRYPTION_KEY); secret tidak pernah ditampilkan di admin.
// Tanpa konfigurasi, halaman Sistem menampilkan status belum
// terkonfigurasi apa adanya — tidak ada backup pura-pura.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/junandia/jugoblog/internal/backup"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/version"
)

type backupObjectView struct {
	Key          string
	SizeKB       int64
	LastModified string
}

type backupView struct {
	Configured   bool
	HasKey       bool
	Bucket       string
	Prefix       string
	Retention    int
	ScheduleHour int
	LastBackup   string
	LastKey      string
	LastRestore  string
	LastError    string
	Objects      []backupObjectView
	ListError    string
}

func (a *App) backupS3() backup.S3 {
	return backup.S3{
		Endpoint:  a.Cfg.BackupS3Endpoint,
		Bucket:    a.Cfg.BackupS3Bucket,
		Region:    a.Cfg.BackupS3Region,
		AccessKey: a.Cfg.BackupS3AccessKey,
		SecretKey: a.Cfg.BackupS3SecretKey,
		Prefix:    a.Cfg.BackupS3Prefix,
	}
}

func (a *App) backupStatus(ctx context.Context) backupView {
	get := func(k string) string { v, _ := a.Store.GetSetting(ctx, k); return v }
	s3 := a.backupS3()
	_, keyErr := backup.ParseKey(a.Cfg.BackupEncryptionKey)
	view := backupView{
		Configured:   s3.Configured(),
		HasKey:       keyErr == nil,
		Bucket:       a.Cfg.BackupS3Bucket,
		Prefix:       a.Cfg.BackupS3Prefix,
		Retention:    a.Cfg.BackupRetention,
		ScheduleHour: a.Cfg.BackupScheduleHour,
		LastBackup:   get("last_backup_at"),
		LastKey:      get("last_backup_key"),
		LastRestore:  get("last_restore_at"),
		LastError:    get("last_backup_error"),
	}
	if view.Configured && view.HasKey {
		listCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		objects, err := s3.ListObjects(listCtx)
		if err != nil {
			view.ListError = "Daftar backup di object storage tidak terbaca: " + err.Error()
		} else {
			for _, o := range objects {
				if !strings.HasPrefix(o.Key, a.Cfg.BackupS3Prefix+"jugoblog-backup-") {
					continue
				}
				view.Objects = append(view.Objects, backupObjectView{
					Key: o.Key, SizeKB: o.Size / 1024,
					LastModified: o.LastModified.In(models.Jakarta).Format("2006-01-02 15:04 WIB"),
				})
			}
		}
	}
	return view
}

// runBackup membuat arsip terenkripsi (database + uploads), mengunggah
// ke object storage, lalu menerapkan retensi. Mengembalikan key +
// ukuran + sha256 arsip terenkripsi.
func (a *App) runBackup(ctx context.Context, trigger string) (string, int64, string, error) {
	if !a.backupMu.TryLock() {
		return "", 0, "", fmt.Errorf("backup lain sedang berjalan")
	}
	defer a.backupMu.Unlock()
	s3 := a.backupS3()
	if !s3.Configured() {
		return "", 0, "", fmt.Errorf("object storage belum terkonfigurasi (BACKUP_S3_ENDPOINT/BUCKET/ACCESS_KEY/SECRET_KEY)")
	}
	key, err := backup.ParseKey(a.Cfg.BackupEncryptionKey)
	if err != nil {
		return "", 0, "", fmt.Errorf("BACKUP_ENCRYPTION_KEY belum valid: %w", err)
	}
	dir := filepath.Join(a.Cfg.DataDir, "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", 0, "", err
	}
	now := time.Now().In(models.Jakarta)
	name := "jugoblog-backup-" + now.Format("20060102-150405") + ".tar.gz.enc"
	encPath := filepath.Join(dir, name)
	plainPath := encPath + ".tmp-plain"
	defer os.Remove(plainPath)
	defer os.Remove(encPath)

	plain, err := os.OpenFile(plainPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", 0, "", err
	}
	manifest := backup.Manifest{
		App: "JuGoBlog", Version: version.Current(), CreatedAt: now,
		Trigger: trigger, Contents: "database.sql + uploads/",
	}
	err = backup.CreateArchive(plain, manifest, func(w io.Writer) error {
		return a.Store.DumpDatabase(ctx, w)
	}, a.Cfg.UploadDir)
	if cerr := plain.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", 0, "", err
	}
	plainFile, err := os.Open(plainPath)
	if err != nil {
		return "", 0, "", err
	}
	encFile, err := os.OpenFile(encPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		plainFile.Close()
		return "", 0, "", err
	}
	err = backup.Encrypt(encFile, plainFile, key)
	plainFile.Close()
	if cerr := encFile.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", 0, "", err
	}
	info, err := os.Stat(encPath)
	if err != nil || info.Size() == 0 {
		return "", 0, "", fmt.Errorf("arsip backup kosong")
	}
	raw, err := os.ReadFile(encPath)
	if err != nil {
		return "", 0, "", err
	}
	sum := sha256.Sum256(raw)
	objectKey := a.Cfg.BackupS3Prefix + name
	if err := s3.PutObject(ctx, objectKey, encPath); err != nil {
		return "", 0, "", err
	}
	deleted, err := s3.PruneRetention(ctx, a.Cfg.BackupRetention)
	if err != nil {
		// Backup sudah terunggah; kegagalan retensi dicatat, bukan
		// menggagalkan backup yang sudah aman di object storage.
		log.Printf("backup %s terunggah, retensi gagal: %v", objectKey, err)
	} else if deleted > 0 {
		log.Printf("backup %s terunggah, retensi menghapus %d arsip lama", objectKey, deleted)
	}
	_ = a.Store.SetSettings(ctx, map[string]string{
		"last_backup_at":    now.Format(time.RFC3339),
		"last_backup_key":   objectKey,
		"last_backup_error": "",
	})
	return objectKey, info.Size(), hex.EncodeToString(sum[:]), nil
}

// BackupNow tombol Backup Sekarang di admin Sistem.
func (a *App) BackupNow(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	objectKey, size, sum, err := a.runBackup(r.Context(), "manual")
	if err != nil {
		_ = a.Store.SetSettings(r.Context(), map[string]string{"last_backup_error": err.Error()})
		a.audit(r, user, "", "system.backup", "system", 0, "backup object storage", "gagal: "+err.Error())
		a.renderSystem(w, r, "", "Backup gagal: "+err.Error(), http.StatusOK)
		return
	}
	a.audit(r, user, "", "system.backup", "system", 0, "backup object storage",
		fmt.Sprintf("%s (%d byte, sha256 %s)", objectKey, size, sum))
	a.renderSystem(w, r, fmt.Sprintf("Backup terenkripsi terunggah: %s (%d KB). Retensi %d arsip terbaru diterapkan.",
		objectKey, size/1024, a.Cfg.BackupRetention), "", http.StatusOK)
}

// RestoreBackup restore 1 klik dari object storage: konfirmasi ketik
// RESTORE + password admin, backup lokal keadaan sekarang wajib dulu,
// dekripsi + verifikasi manifest, terapkan SQL, pulihkan uploads,
// verifikasi tabel + admin ada.
func (a *App) RestoreBackup(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	fail := func(msg string, status int) {
		a.renderSystem(w, r, "", msg, status)
	}
	if r.FormValue("confirm") != "RESTORE" {
		fail("Restore dibatalkan: ketik RESTORE persis untuk konfirmasi.", http.StatusUnprocessableEntity)
		return
	}
	full, err := a.Store.UserByUsername(r.Context(), user.Username)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(full.PasswordHash), []byte(r.FormValue("password"))) != nil {
		a.limiter.recordFail(r, user.Username)
		fail("Restore dibatalkan: password admin salah.", http.StatusUnauthorized)
		return
	}
	objectKey := strings.TrimSpace(r.FormValue("key"))
	if !strings.HasPrefix(objectKey, a.Cfg.BackupS3Prefix+"jugoblog-backup-") ||
		!strings.HasSuffix(objectKey, ".tar.gz.enc") || strings.Contains(objectKey, "..") {
		fail("Restore dibatalkan: kunci backup tidak valid.", http.StatusUnprocessableEntity)
		return
	}
	key, err := backup.ParseKey(a.Cfg.BackupEncryptionKey)
	if err != nil {
		fail("Restore dibatalkan: BACKUP_ENCRYPTION_KEY belum valid.", http.StatusOK)
		return
	}
	ctx := r.Context()
	dir := filepath.Join(a.Cfg.DataDir, "backups")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		fail("Restore gagal: folder backup tidak bisa dibuat.", http.StatusInternalServerError)
		return
	}
	encPath := filepath.Join(dir, "restore-unduhan-"+randomHex(4)+".tar.gz.enc")
	defer os.Remove(encPath)
	if err := a.backupS3().GetObject(ctx, objectKey, encPath); err != nil {
		fail("Restore gagal mengunduh backup: "+err.Error(), http.StatusOK)
		return
	}
	encFile, err := os.Open(encPath)
	if err != nil {
		fail("Restore gagal membaca unduhan.", http.StatusInternalServerError)
		return
	}
	var plain bytes.Buffer
	err = backup.Decrypt(&plain, encFile, key)
	encFile.Close()
	if err != nil {
		fail("Restore dibatalkan sebelum data disentuh: "+err.Error(), http.StatusOK)
		return
	}
	uploadsTmp, err := os.MkdirTemp(dir, "restore-uploads-*")
	if err != nil {
		fail("Restore gagal: folder sementara tidak bisa dibuat.", http.StatusInternalServerError)
		return
	}
	defer os.RemoveAll(uploadsTmp)
	var sqlBuf bytes.Buffer
	manifest, err := backup.ExtractArchive(bytes.NewReader(plain.Bytes()), &sqlBuf, uploadsTmp)
	if err != nil {
		fail("Restore dibatalkan sebelum data disentuh: "+err.Error(), http.StatusOK)
		return
	}
	// Backup lokal keadaan sekarang wajib berhasil dulu.
	localName, err := a.backupBeforeReinstall(ctx)
	if err != nil {
		fail("Restore dibatalkan karena backup lokal keadaan sekarang gagal. Data tidak diubah.", http.StatusInternalServerError)
		return
	}
	stmts, tables, err := a.Store.RestoreSQL(ctx, sqlBuf.String())
	if err != nil {
		log.Printf("restore %s oleh %s gagal di tengah: %v (backup lokal %s)", objectKey, user.Username, err, localName)
		fail("Restore gagal di tengah: "+err.Error()+" Backup lokal keadaan sebelum restore: "+localName, http.StatusInternalServerError)
		return
	}
	// Pulihkan uploads: folder lama dipindah jadi cadangan, bukan dihapus.
	oldUploads := ""
	if _, err := os.Stat(a.Cfg.UploadDir); err == nil {
		oldUploads = a.Cfg.UploadDir + ".sebelum-restore-" + time.Now().In(models.Jakarta).Format("20060102-150405")
		if err := os.Rename(a.Cfg.UploadDir, oldUploads); err != nil {
			log.Printf("restore uploads: folder lama tidak bisa dipindah: %v", err)
			oldUploads = ""
		}
	}
	if err := copyDir(uploadsTmp, a.Cfg.UploadDir); err != nil {
		log.Printf("restore uploads gagal sebagian: %v (cadangan lama: %s)", err, oldUploads)
	}
	hasAdmin, _ := a.Store.HasAdmin(ctx)
	now := time.Now().In(models.Jakarta).Format(time.RFC3339)
	_ = a.Store.SetSettings(ctx, map[string]string{
		"last_restore_at": now, "last_restore_key": objectKey,
	})
	a.InvalidateRedirects()
	a.audit(r, user, "", "system.restore", "system", 0, "restore backup object storage",
		fmt.Sprintf("%s (versi %s, %d statement, %d tabel, backup lokal %s)",
			objectKey, manifest.Version, stmts, tables, localName))
	msg := fmt.Sprintf("Restore selesai dari %s (backup versi %s): %d statement diterapkan, %d tabel terverifikasi, uploads dipulihkan.",
		objectKey, manifest.Version, stmts, tables)
	if !hasAdmin {
		msg += " Peringatan: tidak ada user admin di hasil restore — periksa segera."
	}
	if oldUploads != "" {
		msg += " Uploads lama dicadangkan di " + oldUploads + "."
	}
	a.renderSystem(w, r, msg, "", http.StatusOK)
}

func copyDir(src, dst string) error {
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		return os.WriteFile(target, raw, 0o600)
	})
}

// maybeScheduledBackup dipanggil ticker semenit: backup harian pada
// jam BACKUP_SCHEDULE_HOUR WIB bila terkonfigurasi dan belum backup
// hari ini. Percobaan gagal tidak diulang tiap menit (maks 1x/jam).
func (a *App) maybeScheduledBackup(ctx context.Context) {
	if a.Cfg.BackupScheduleHour < 0 || !a.backupS3().Configured() {
		return
	}
	if _, err := backup.ParseKey(a.Cfg.BackupEncryptionKey); err != nil {
		return
	}
	now := time.Now().In(models.Jakarta)
	if now.Hour() != a.Cfg.BackupScheduleHour {
		return
	}
	today := now.Format("2006-01-02")
	last, _ := a.Store.GetSetting(ctx, "last_backup_at")
	if strings.HasPrefix(last, today) {
		return
	}
	attempt, _ := a.Store.GetSetting(ctx, "last_backup_attempt")
	if t, err := time.Parse(time.RFC3339, attempt); err == nil && time.Since(t) < time.Hour {
		return
	}
	_ = a.Store.SetSettings(ctx, map[string]string{"last_backup_attempt": now.Format(time.RFC3339)})
	objectKey, size, _, err := a.runBackup(ctx, "terjadwal")
	if err != nil {
		log.Printf("backup terjadwal gagal: %v", err)
		_ = a.Store.SetSettings(ctx, map[string]string{"last_backup_error": err.Error()})
		return
	}
	log.Printf("backup terjadwal terunggah: %s (%d byte)", objectKey, size)
}

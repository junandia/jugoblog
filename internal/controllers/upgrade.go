package controllers

// Upgrade satu klik via admin Sistem: unduh asset resmi GitHub
// Release, verifikasi sha256, backup database + binary lama, ganti
// binary atomik, restart diri sendiri. Rollback otomatis ditangani
// penanda pending (internal/upgrade) + startup di cmd/jugoblog +
// entrypoint Docker. Hanya admin, wajib centang konfirmasi, password
// admin ulang, dan CSRF (middleware admin di routes).

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/updatecheck"
	"github.com/junandia/jugoblog/internal/upgrade"
	"github.com/junandia/jugoblog/internal/version"
)

// Upgrade menangani POST /admin/system/upgrade.
func (a *App) Upgrade(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireAdmin(w, r)
	if !ok {
		return
	}
	from := version.Current()
	fail := func(status int, msg, auditDetail string) {
		a.audit(r, user, "", "system.upgrade_failed", "system", 0,
			"upgrade dari "+from, auditDetail)
		log.Printf("upgrade oleh %s dibatalkan: %s", user.Username, auditDetail)
		a.renderSystem(w, r, "", msg, status)
	}
	if a.limiter.blocked(r, user.Username) {
		fail(http.StatusTooManyRequests,
			"Terlalu banyak percobaan gagal. Coba lagi dalam 15 menit.",
			"upgrade "+from+": diblokir rate limit")
		return
	}
	if r.FormValue("confirm") != "1" {
		fail(http.StatusUnprocessableEntity,
			"Upgrade dibatalkan: centang konfirmasi dulu.",
			"upgrade "+from+": konfirmasi tidak dicentang")
		return
	}
	full, err := a.Store.UserByUsername(r.Context(), user.Username)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(full.PasswordHash), []byte(r.FormValue("password"))) != nil {
		a.limiter.recordFail(r, user.Username)
		fail(http.StatusUnauthorized,
			"Upgrade dibatalkan: password admin salah.",
			"upgrade "+from+": password admin salah")
		return
	}
	a.limiter.reset(r, user.Username)
	if !a.upgradeMu.TryLock() {
		fail(http.StatusConflict,
			"Upgrade lain sedang berjalan. Tunggu sampai selesai.",
			"upgrade "+from+": upgrade lain sedang berjalan")
		return
	}
	defer a.upgradeMu.Unlock()

	assetName, supported := upgrade.CurrentAssetName()
	if !supported {
		fail(http.StatusUnprocessableEntity,
			fmt.Sprintf("Upgrade satu klik tidak didukung di platform %s/%s. Asset rilis baku hanya linux/amd64 dan windows/amd64; update manual oleh operator server.", runtime.GOOS, runtime.GOARCH),
			"upgrade "+from+": platform "+runtime.GOOS+"/"+runtime.GOARCH+" tidak didukung")
		return
	}
	exePath, err := upgrade.ExecutablePath()
	if err != nil {
		fail(http.StatusInternalServerError, "Upgrade dibatalkan: lokasi binary tidak diketahui. Periksa log server.",
			"upgrade "+from+": executable tidak diketahui: "+err.Error())
		return
	}
	if !upgrade.DirWritable(filepath.Dir(exePath)) {
		fail(http.StatusInternalServerError,
			"Upgrade dibatalkan: folder binary ("+filepath.Dir(exePath)+") tidak bisa ditulis user aplikasi. Perbaiki izin folder itu, atau update manual oleh operator server.",
			"upgrade "+from+": folder binary tidak bisa ditulis")
		return
	}

	// Ambil release terbaru segar dari API (bukan cache) agar asset
	// yang diunduh persis release yang diverifikasi.
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	checker := updatecheck.Checker{BaseURL: a.Cfg.GitHubAPIURL, Repo: a.Cfg.GitHubRepo, Token: a.Cfg.GitHubToken}
	rel, err := checker.Latest(ctx)
	cancel()
	if err != nil {
		fail(http.StatusBadGateway,
			"Upgrade dibatalkan: release terbaru tidak bisa diambil dari GitHub. Coba lagi nanti.",
			"upgrade "+from+": ambil release gagal: "+err.Error())
		return
	}
	to := rel.Version
	if !updatecheck.IsNewer(from, to) {
		fail(http.StatusUnprocessableEntity,
			"Sudah versi terbaru ("+from+"); tidak ada yang di-upgrade.",
			"upgrade "+from+" -> "+to+": bukan versi lebih baru")
		return
	}
	asset, okAsset := rel.AssetByName(assetName)
	checksumsAsset, okSums := rel.AssetByName(upgrade.ChecksumsName)
	if !okAsset || !okSums {
		fail(http.StatusUnprocessableEntity,
			"Upgrade dibatalkan: release v"+to+" tidak menyediakan asset "+assetName+" dan/atau checksums.txt. Update manual oleh operator server.",
			"upgrade "+from+" -> "+to+": asset/checksums tidak ada di release")
		return
	}

	a.audit(r, user, "", "system.upgrade_started", "system", 0,
		"upgrade "+from+" -> "+to, "asset "+assetName+" dari github.com/"+a.Cfg.GitHubRepo+" release "+rel.Tag)
	log.Printf("upgrade dimulai oleh %s: %s -> %s (%s)", user.Username, from, to, assetName)

	dl := upgrade.Downloader{Repo: a.Cfg.GitHubRepo, APIBaseURL: a.Cfg.GitHubAPIURL,
		Token: a.Cfg.GitHubToken, Version: from}
	dlCtx, dlCancel := context.WithTimeout(r.Context(), 6*time.Minute)
	defer dlCancel()
	sumsRaw, err := dl.Fetch(dlCtx, checksumsAsset.BrowserDownloadURL, upgrade.MaxChecksumsBytes)
	if err != nil {
		fail(http.StatusBadGateway, "Upgrade dibatalkan: checksums.txt tidak bisa diunduh/diverifikasi. Versi tidak berubah.",
			"upgrade "+from+" -> "+to+": unduh checksums gagal: "+err.Error())
		return
	}
	wantHash, okHash := upgrade.ParseChecksums(string(sumsRaw))[assetName]
	if !okHash {
		fail(http.StatusUnprocessableEntity,
			"Upgrade dibatalkan: checksums.txt release v"+to+" tidak memuat hash untuk "+assetName+". Versi tidak berubah.",
			"upgrade "+from+" -> "+to+": checksum asset tidak ada")
		return
	}
	binary, err := dl.Fetch(dlCtx, asset.BrowserDownloadURL, upgrade.MaxBinaryBytes)
	if err != nil {
		fail(http.StatusBadGateway, "Upgrade dibatalkan: binary release tidak bisa diunduh. Versi tidak berubah.",
			"upgrade "+from+" -> "+to+": unduh binary gagal: "+err.Error())
		return
	}
	if got := upgrade.SHA256Hex(binary); got != wantHash {
		fail(http.StatusUnprocessableEntity,
			"Upgrade dibatalkan: sha256 binary tidak cocok dengan checksums.txt release. Versi tidak berubah.",
			"upgrade "+from+" -> "+to+": sha256 tidak cocok")
		return
	}

	// Backup wajib sebelum ganti: database + binary lama. Salah satu
	// gagal = batal tanpa perubahan binary.
	dbBackupPath, dbBackupName, err := a.backupDatabase(r.Context(), "backup-sebelum-upgrade-")
	if err != nil {
		fail(http.StatusInternalServerError, "Upgrade dibatalkan karena backup database gagal. Versi tidak berubah.",
			"upgrade "+from+" -> "+to+": backup database gagal: "+err.Error())
		return
	}
	backupDir := filepath.Join(a.Cfg.DataDir, "backups")
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		fail(http.StatusInternalServerError, "Upgrade dibatalkan: folder backup tidak bisa dibuat. Versi tidak berubah.",
			"upgrade "+from+" -> "+to+": folder backup gagal: "+err.Error())
		return
	}
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	binBackupName := "jugoblog-" + from + "-sebelum-upgrade-" +
		time.Now().In(models.Jakarta).Format("20060102-150405") + ext
	binBackupPath := filepath.Join(backupDir, binBackupName)
	if err := upgrade.CopyFile(exePath, binBackupPath, 0o700); err != nil {
		fail(http.StatusInternalServerError, "Upgrade dibatalkan karena backup binary lama gagal. Versi tidak berubah.",
			"upgrade "+from+" -> "+to+": backup binary gagal: "+err.Error())
		return
	}

	// Penanda pending sebelum ganti+restart: binary baru wajib
	// membuktikan migration + health check, kalau tidak rollback.
	pending := upgrade.Pending{
		FromVersion: from, ToVersion: to,
		BackupBinary: binBackupPath, DBBackup: dbBackupPath,
		Username: user.Username, StartedAt: time.Now().UTC(), Attempts: 0,
	}
	if err := upgrade.WritePending(a.Cfg.DataDir, pending); err != nil {
		fail(http.StatusInternalServerError, "Upgrade dibatalkan: penanda rollback tidak bisa ditulis. Versi tidak berubah.",
			"upgrade "+from+" -> "+to+": tulis penanda pending gagal: "+err.Error())
		return
	}
	if err := upgrade.ReplaceBinary(exePath, binary); err != nil {
		_ = upgrade.RemovePending(a.Cfg.DataDir)
		fail(http.StatusInternalServerError, "Upgrade dibatalkan: binary baru tidak bisa dipasang. Versi tidak berubah.",
			"upgrade "+from+" -> "+to+": ganti binary gagal: "+err.Error())
		return
	}
	log.Printf("upgrade %s -> %s: binary terpasang, backup DB %s, backup binary %s; restart sekarang",
		from, to, dbBackupName, binBackupName)

	// Respons sukses dikirim + flush sebelum restart.
	flash := "Upgrade ke v" + to + " terpasang (dari v" + from + "). Server sedang restart; " +
		"muat ulang halaman ini sebentar lagi untuk memastikan versi baru. " +
		"Backup database: " + dbBackupName + ". Backup binary lama: " + binBackupName + "."
	a.renderSystem(w, r, flash, "", http.StatusOK)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
	go func() {
		time.Sleep(700 * time.Millisecond)
		if err := upgrade.Restart(exePath); err != nil {
			// Binary baru sudah terpasang tetapi proses lama masih
			// jalan; penanda pending sengaja dibiarkan agar start
			// berikutnya (restart manual/service manager) tetap
			// melewati health check + rollback bila gagal.
			log.Printf("upgrade %s -> %s: restart otomatis gagal (%v); restart manual diperlukan, penanda pending dibiarkan", from, to, err)
			_ = a.Store.InsertAudit(context.Background(), models.AuditEntry{
				Username: user.Username, Action: "system.upgrade_failed",
				ObjectType: "system", ObjectLabel: "upgrade " + from + " -> " + to,
				Details: "binary terpasang tetapi restart otomatis gagal; restart manual diperlukan",
			})
		}
	}()
}

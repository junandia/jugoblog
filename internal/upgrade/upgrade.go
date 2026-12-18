// Package upgrade mengimplementasikan upgrade satu klik JuGoBlog dari
// GitHub Releases: unduh asset resmi, verifikasi sha256 terhadap
// checksums.txt release yang sama, backup, ganti binary atomik, restart,
// dan penanda pending untuk rollback otomatis bila binary baru gagal.
//
// Asset rilis baku (dibuat proses release, bukan package ini):
//
//	jugoblog-linux-amd64
//	jugoblog-windows-amd64.exe
//	checksums.txt   (format sha256sum: "<hash>  <nama>")
//
// Keamanan URL: produksi hanya menerima asset https dari github.com
// dengan path /<repo>/releases/download/. Bila GITHUB_API_URL dioverride
// (server mock lokal untuk test), host asset boleh sama dengan host API
// mock tersebut — lihat ValidateAssetURL. Default produksi tetap ketat.
package upgrade

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Batas ukuran unduhan.
const (
	MaxBinaryBytes    = 100 << 20 // 100 MB
	MaxChecksumsBytes = 1 << 20   // 1 MB
)

// ChecksumsName adalah nama asset checksum baku.
const ChecksumsName = "checksums.txt"

// AssetName memilih nama asset rilis untuk platform tertentu.
// Platform di luar linux/amd64 dan windows/amd64 tidak didukung
// upgrade satu klik (ok=false); update manual tetap bisa.
func AssetName(goos, goarch string) (string, bool) {
	switch goos + "/" + goarch {
	case "linux/amd64":
		return "jugoblog-linux-amd64", true
	case "windows/amd64":
		return "jugoblog-windows-amd64.exe", true
	default:
		return "", false
	}
}

// CurrentAssetName adalah AssetName untuk platform yang sedang berjalan.
func CurrentAssetName() (string, bool) {
	return AssetName(runtime.GOOS, runtime.GOARCH)
}

// ParseChecksums mem-parse isi checksums.txt format sha256sum:
// tiap baris "<hash-hex>  <nama>" (nama boleh diawali "*" mode binary,
// atau path; yang disimpan basename-nya). Baris kosong/komentar dan
// baris rusak diabaikan; hash dinormalkan huruf kecil.
func ParseChecksums(text string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		hash := strings.ToLower(fields[0])
		if len(hash) != 64 {
			continue
		}
		if _, err := hex.DecodeString(hash); err != nil {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
		out[name] = hash
	}
	return out
}

// ValidateAssetURL memastikan URL asset berasal dari release resmi repo
// terkonfigurasi. Aturan:
//
//   - apiBaseURL kosong atau https://api.github.com (produksi): URL wajib
//     https, host persis github.com, path diawali /<repo>/releases/download/.
//   - apiBaseURL dioverride (mock test lokal): host asset wajib sama
//     dengan host API mock dan skema sama dengan skema API mock; path
//     tetap wajib /<repo>/releases/download/. Ini hanya aktif bila
//     operator sendiri mengoverride GITHUB_API_URL di config server.
func ValidateAssetURL(rawURL, repo, apiBaseURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("URL asset tidak valid: %w", err)
	}
	if repo == "" {
		repo = "junandia/jugoblog"
	}
	wantPrefix := "/" + strings.Trim(repo, "/") + "/releases/download/"
	if !strings.HasPrefix(u.Path, wantPrefix) {
		return fmt.Errorf("path asset %q bukan release resmi %s", u.Path, repo)
	}
	api := strings.TrimRight(strings.TrimSpace(apiBaseURL), "/")
	if api == "" || api == "https://api.github.com" {
		if u.Scheme != "https" {
			return fmt.Errorf("URL asset wajib https")
		}
		if u.Host != "github.com" {
			return fmt.Errorf("host asset %q bukan github.com", u.Host)
		}
		return nil
	}
	au, err := url.Parse(api)
	if err != nil || au.Host == "" {
		return fmt.Errorf("GITHUB_API_URL tidak valid")
	}
	if u.Host != au.Host || u.Scheme != au.Scheme {
		return fmt.Errorf("host asset %q tidak sama dengan host API terkonfigurasi %q", u.Host, au.Host)
	}
	return nil
}

// validateRedirectURL memeriksa tujuan redirect unduhan. GitHub
// mengarahkan unduhan asset ke host *.githubusercontent.com; hanya itu
// (dan github.com sendiri) yang diterima di produksi. Mode mock:
// redirect wajib tetap di host mock yang sama.
func validateRedirectURL(rawURL, repo, apiBaseURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	api := strings.TrimRight(strings.TrimSpace(apiBaseURL), "/")
	if api == "" || api == "https://api.github.com" {
		if u.Scheme != "https" {
			return fmt.Errorf("redirect asset wajib https")
		}
		if u.Host == "github.com" || strings.HasSuffix(u.Host, ".githubusercontent.com") {
			return nil
		}
		return fmt.Errorf("redirect asset ke host tak dikenal %q ditolak", u.Host)
	}
	au, err := url.Parse(api)
	if err != nil {
		return err
	}
	if u.Host != au.Host || u.Scheme != au.Scheme {
		return fmt.Errorf("redirect asset keluar host API terkonfigurasi ditolak")
	}
	return nil
}

// Downloader mengunduh asset release dengan batas ukuran dan timeout.
// Token opsional hanya dikirim ke github.com/api.github.com (atau host
// mock terkonfigurasi) dan tidak pernah dicatat ke log/audit.
type Downloader struct {
	Repo       string
	APIBaseURL string
	Token      string
	Version    string // versi berjalan, untuk User-Agent
	Client     *http.Client
}

func (d Downloader) client() *http.Client {
	if d.Client != nil {
		return d.Client
	}
	return &http.Client{
		Timeout: 5 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return fmt.Errorf("terlalu banyak redirect")
			}
			return validateRedirectURL(req.URL.String(), d.Repo, d.APIBaseURL)
		},
	}
}

// Fetch mengunduh satu asset (URL sudah divalidasi ulang di sini) dan
// mengembalikan isinya, menolak isi melebihi maxBytes.
func (d Downloader) Fetch(ctx context.Context, rawURL string, maxBytes int64) ([]byte, error) {
	if err := ValidateAssetURL(rawURL, d.Repo, d.APIBaseURL); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	ua := "JuGoBlog-Upgrade"
	if d.Version != "" {
		ua += "/" + d.Version
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "application/octet-stream")
	if d.Token != "" {
		req.Header.Set("Authorization", "Bearer "+d.Token)
	}
	resp, err := d.client().Do(req)
	if err != nil {
		return nil, fmt.Errorf("unduh asset gagal: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unduh asset: server membalas status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("baca asset gagal: %w", err)
	}
	if int64(len(body)) > maxBytes {
		return nil, fmt.Errorf("asset melebihi batas %d byte", maxBytes)
	}
	if len(body) == 0 {
		return nil, fmt.Errorf("asset kosong")
	}
	return body, nil
}

// SHA256Hex menghitung hash sha256 hex huruf kecil.
func SHA256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Pending adalah penanda upgrade yang belum terbukti sehat, ditulis ke
// <data>/upgrade-pending.json sebelum binary diganti+restart. Binary
// baru menghapusnya setelah migration + health check lolos; kegagalan
// sebelum itu memicu rollback ke BackupBinary. Attempts menghitung
// berapa kali binary baru sudah start dengan penanda ini (anti loop:
// start ketiga langsung rollback).
type Pending struct {
	FromVersion  string    `json:"from_version"`
	ToVersion    string    `json:"to_version"`
	BackupBinary string    `json:"backup_binary"`
	DBBackup     string    `json:"db_backup,omitempty"`
	Username     string    `json:"username,omitempty"`
	StartedAt    time.Time `json:"started_at"`
	Attempts     int       `json:"attempts"`
}

// PendingPath adalah lokasi file penanda di folder data.
func PendingPath(dataDir string) string {
	return filepath.Join(dataDir, "upgrade-pending.json")
}

// WritePending menulis penanda secara atomik (izin 600).
func WritePending(dataDir string, p Pending) error {
	return writeJSONAtomic(PendingPath(dataDir), p)
}

// ReadPending membaca penanda; ok=false bila tidak ada.
func ReadPending(dataDir string) (Pending, bool, error) {
	raw, err := os.ReadFile(PendingPath(dataDir))
	if os.IsNotExist(err) {
		return Pending{}, false, nil
	}
	if err != nil {
		return Pending{}, false, err
	}
	var p Pending
	if err := json.Unmarshal(raw, &p); err != nil {
		return Pending{}, false, fmt.Errorf("penanda upgrade rusak: %w", err)
	}
	return p, true, nil
}

// RemovePending menghapus penanda (tidak error bila sudah tidak ada).
func RemovePending(dataDir string) error {
	err := os.Remove(PendingPath(dataDir))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// Result mencatat hasil akhir upgrade yang perlu diaudit oleh proses
// berikutnya (mis. rollback yang dilakukan entrypoint Docker saat
// binary baru bahkan tidak bisa start, sehingga audit tidak bisa
// ditulis saat itu juga). Binary yang sehat berikutnya membaca file
// ini, menulis audit log, lalu menghapusnya.
type Result struct {
	Action      string    `json:"action"` // system.upgrade_rollback | system.upgrade_failed
	FromVersion string    `json:"from_version"`
	ToVersion   string    `json:"to_version"`
	Username    string    `json:"username,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	At          time.Time `json:"at"`
}

// ResultPath adalah lokasi file hasil di folder data.
func ResultPath(dataDir string) string {
	return filepath.Join(dataDir, "upgrade-last-result.json")
}

// WriteResult menulis file hasil secara atomik (izin 600).
func WriteResult(dataDir string, r Result) error {
	return writeJSONAtomic(ResultPath(dataDir), r)
}

// ReadResult membaca file hasil; ok=false bila tidak ada.
func ReadResult(dataDir string) (Result, bool, error) {
	raw, err := os.ReadFile(ResultPath(dataDir))
	if os.IsNotExist(err) {
		return Result{}, false, nil
	}
	if err != nil {
		return Result{}, false, err
	}
	var r Result
	if err := json.Unmarshal(raw, &r); err != nil {
		return Result{}, false, err
	}
	return r, true, nil
}

// RemoveResult menghapus file hasil.
func RemoveResult(dataDir string) error {
	err := os.Remove(ResultPath(dataDir))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func writeJSONAtomic(path string, v any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp, err := os.CreateTemp(dir, ".upgrade-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// ExecutablePath mengembalikan path binary yang sedang berjalan
// (symlink diselesaikan agar penggantian mengenai file aslinya).
func ExecutablePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe, nil
}

// DirWritable membuktikan folder bisa ditulis (syarat ganti binary:
// folder executable wajib bisa ditulis user aplikasi).
func DirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".jugoblog-upgrade-test-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return true
}

// CopyFile menyalin file dengan izin perm, fsync sebelum selesai.
func CopyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Chmod(perm); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// writeTempBinary menulis isi binary baru ke file temp di folder yang
// sama dengan executable (syarat rename atomik satu filesystem),
// chmod +x, fsync. Pemanggil me-rename atau menghapusnya.
func writeTempBinary(dir string, content []byte) (string, error) {
	tmp, err := os.CreateTemp(dir, ".jugoblog-new-*")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	fail := func(err error) (string, error) {
		tmp.Close()
		os.Remove(tmpName)
		return "", err
	}
	if _, err := tmp.Write(content); err != nil {
		return fail(err)
	}
	if err := tmp.Chmod(0o755); err != nil {
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return "", err
	}
	return tmpName, nil
}

// ReplaceBinary mengganti executable di exePath dengan content secara
// atomik (implementasi per-OS di replace_unix.go / replace_windows.go).
func ReplaceBinary(exePath string, content []byte) error {
	tmpName, err := writeTempBinary(filepath.Dir(exePath), content)
	if err != nil {
		return err
	}
	defer os.Remove(tmpName) // no-op setelah rename sukses
	return renameOver(tmpName, exePath)
}

// RestoreBinary memulihkan executable dari file backup (rollback).
func RestoreBinary(exePath, backupPath string) error {
	content, err := os.ReadFile(backupPath)
	if err != nil {
		return err
	}
	if len(content) == 0 {
		return fmt.Errorf("backup binary kosong")
	}
	return ReplaceBinary(exePath, content)
}

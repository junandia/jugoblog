// Package config membaca konfigurasi JuGoBlog.
//
// Urutan prioritas (yang menang terakhir):
//  1. Default bawaan.
//  2. File config hasil installer web (data/config.env, chmod 600).
//  3. Environment variable — selalu menang atas file config, supaya
//     staging/production yang dikelola lewat env tidak berubah perilaku.
//
// Kredensial tidak pernah hardcode di kode dan file config hasil
// installer tidak ikut repo (folder data/ diblokir .gitignore).
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Config menampung konfigurasi aplikasi.
type Config struct {
	Port            string
	Env             string // development, staging, production
	SiteURL         string // tanpa trailing slash, untuk canonical/sitemap/RSS
	SiteTitle       string
	SiteDescription string
	Timezone        string
	Language        string
	NoIndex         bool // true di staging: robots.txt disallow + X-Robots-Tag
	UploadDir       string
	DataDir         string
	ConfigFile      string // path file config installer
	InstalledMarker bool   // INSTALLED=1 di file config installer
	DBHost          string
	DBPort          string
	DBName          string
	DBUser          string
	DBPass          string
	// DBFromEnv true bila DB_HOST/DB_NAME/DB_USER datang dari environment
	// (bukan file config). Dipakai startup: env staging/production yang
	// databasenya tidak terjangkau adalah error operator, bukan alasan
	// membuka installer.
	DBFromEnv bool
	// GitHubToken opsional untuk cek release GitHub (repo public; token opsional untuk rate limit); tidak pernah
	// ditampilkan. GitHubRepo/GITHUB_API_URL bisa diganti (test/mirror).
	GitHubToken  string
	GitHubRepo   string
	GitHubAPIURL string
	// HealthToken opsional (env HEALTH_TOKEN): membuka /healthz/detail
	// untuk monitor eksternal tanpa sesi admin. Tidak pernah ditampilkan.
	HealthToken string
	// Terjemahan otomatis artikel (auto-translate ID<->EN). Nilai env
	// ini meng-override Pengaturan Terjemahan di admin Sistem.
	// API key tidak pernah ditampilkan.
	TranslateProvider  string // TRANSLATE_PROVIDER: mymemory|libretranslate|deepl|google
	LibreTranslateURL  string // LIBRETRANSLATE_URL
	DeepLAPIKey        string // DEEPL_API_KEY
	GoogleTranslateKey string // GOOGLE_TRANSLATE_API_KEY
	MyMemoryEmail      string // MYMEMORY_EMAIL (opsional, kuota lebih besar)
	// Backup otomatis ke object storage kompatibel S3 (kartu #35).
	// Secret/kunci tidak pernah ditampilkan di admin.
	BackupS3Endpoint    string // BACKUP_S3_ENDPOINT
	BackupS3Bucket      string // BACKUP_S3_BUCKET
	BackupS3Region      string // BACKUP_S3_REGION (R2: auto)
	BackupS3AccessKey   string // BACKUP_S3_ACCESS_KEY
	BackupS3SecretKey   string // BACKUP_S3_SECRET_KEY
	BackupS3Prefix      string // BACKUP_S3_PREFIX (default jugoblog/)
	BackupEncryptionKey string // BACKUP_ENCRYPTION_KEY (32 byte base64/hex)
	BackupRetention     int    // BACKUP_RETENTION_COUNT (default 14)
	BackupScheduleHour  int    // BACKUP_SCHEDULE_HOUR WIB 0-23, -1 = mati (default 2)
	// AdsTxt isi /ads.txt milik situs ini (env ADS_TXT, baris dipisah
	// ";" atau newline). Kosong = /ads.txt 404; tidak ada publisher
	// bawaan supaya instalasi orang lain tidak menyajikan ads.txt salah.
	AdsTxt string
	// IndexNowEndpoint endpoint pengiriman IndexNow (kartu #65).
	// Default resmi https://api.indexnow.org/indexnow; env
	// INDEXNOW_ENDPOINT hanya untuk test/mock lokal atau mirror
	// resmi lain. Bukan rahasia, tidak pernah berisi kunci.
	IndexNowEndpoint string
}

// FilePath menentukan lokasi file config installer:
// $JUGOBLOG_CONFIG, atau $DATA_DIR/config.env, atau data/config.env.
func FilePath() string {
	if v := os.Getenv("JUGOBLOG_CONFIG"); v != "" {
		return v
	}
	dir := os.Getenv("DATA_DIR")
	if dir == "" {
		dir = "data"
	}
	return filepath.Join(dir, "config.env")
}

// Load membaca konfigurasi: default < file config installer < environment.
func Load() Config {
	fileVals := map[string]string{}
	if raw, err := os.ReadFile(FilePath()); err == nil {
		fileVals = ParseEnvFile(string(raw))
	}
	get := func(key, def string) string {
		if v := os.Getenv(key); v != "" {
			return v
		}
		if v, ok := fileVals[key]; ok && v != "" {
			return v
		}
		return def
	}
	dataDir := get("DATA_DIR", "data")
	cfg := Config{
		Port:                get("APP_PORT", "8080"),
		Env:                 get("APP_ENV", "development"),
		SiteURL:             strings.TrimRight(get("SITE_URL", "http://localhost:8080"), "/"),
		SiteTitle:           get("SITE_TITLE", "JuGoBlog"),
		SiteDescription:     get("SITE_DESCRIPTION", "Blog yang berjalan di JuGoBlog"),
		Timezone:            get("TIMEZONE", "Asia/Jakarta"),
		Language:            get("LANGUAGE", "id"),
		UploadDir:           get("UPLOAD_DIR", "uploads"),
		DataDir:             dataDir,
		ConfigFile:          FilePath(),
		DBHost:              get("DB_HOST", ""),
		DBPort:              get("DB_PORT", "3306"),
		DBName:              get("DB_NAME", ""),
		DBUser:              get("DB_USER", ""),
		DBPass:              get("DB_PASSWORD", ""),
		GitHubToken:         get("GITHUB_TOKEN", ""),
		GitHubRepo:          get("GITHUB_REPO", "junandia/jugoblog"),
		GitHubAPIURL:        get("GITHUB_API_URL", "https://api.github.com"),
		HealthToken:         get("HEALTH_TOKEN", ""),
		TranslateProvider:   get("TRANSLATE_PROVIDER", ""),
		LibreTranslateURL:   get("LIBRETRANSLATE_URL", ""),
		DeepLAPIKey:         get("DEEPL_API_KEY", ""),
		GoogleTranslateKey:  get("GOOGLE_TRANSLATE_API_KEY", ""),
		MyMemoryEmail:       get("MYMEMORY_EMAIL", ""),
		BackupS3Endpoint:    get("BACKUP_S3_ENDPOINT", ""),
		BackupS3Bucket:      get("BACKUP_S3_BUCKET", ""),
		BackupS3Region:      get("BACKUP_S3_REGION", "auto"),
		BackupS3AccessKey:   get("BACKUP_S3_ACCESS_KEY", ""),
		BackupS3SecretKey:   get("BACKUP_S3_SECRET_KEY", ""),
		BackupS3Prefix:      get("BACKUP_S3_PREFIX", "jugoblog/"),
		BackupEncryptionKey: get("BACKUP_ENCRYPTION_KEY", ""),
		BackupRetention:     14,
		BackupScheduleHour:  2,
		AdsTxt:              get("ADS_TXT", ""),
		IndexNowEndpoint:    get("INDEXNOW_ENDPOINT", "https://api.indexnow.org/indexnow"),
	}
	if v := get("BACKUP_RETENTION_COUNT", ""); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.BackupRetention = n
		}
	}
	if v := get("BACKUP_SCHEDULE_HOUR", ""); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= -1 && n <= 23 {
			cfg.BackupScheduleHour = n
		}
	}
	cfg.InstalledMarker = fileVals["INSTALLED"] == "1"
	cfg.DBFromEnv = os.Getenv("DB_HOST") != "" && os.Getenv("DB_NAME") != "" && os.Getenv("DB_USER") != ""
	if v := get("NOINDEX", ""); v != "" {
		cfg.NoIndex, _ = strconv.ParseBool(v)
	} else {
		cfg.NoIndex = cfg.Env == "staging"
	}
	return cfg
}

// DBConfigured melaporkan apakah konfigurasi database lengkap.
// Bila tidak, aplikasi masuk mode installer web di /install/.
func (c Config) DBConfigured() bool {
	return c.DBHost != "" && c.DBName != "" && c.DBUser != ""
}

// ParseEnvFile mem-parse format KEY=VALUE sederhana (satu per baris,
// nilai boleh di-quote tunggal/ganda). Baris komentar dan kosong diabaikan.
func ParseEnvFile(text string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if len(val) >= 2 {
			if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
				if unq, err := strconv.Unquote(val); err == nil && val[0] == '"' {
					val = unq
				} else {
					val = val[1 : len(val)-1]
				}
			}
		}
		out[key] = val
	}
	return out
}

// WriteFile menulis file config installer secara atomik dengan izin 600.
// Folder tujuan dibuat 700 bila belum ada.
func WriteFile(path string, vals map[string]string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("# Konfigurasi JuGoBlog — dibuat installer web. JANGAN commit file ini.\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "%s=%s\n", k, strconv.Quote(vals[k]))
	}
	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(b.String()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

// WritableDir membuktikan folder bisa ditulis (dibuat bila belum ada).
func WritableDir(dir string) bool {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false
	}
	f, err := os.CreateTemp(dir, ".jugoblog-write-test-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	return true
}

// InstalledLockPath adalah file penanda ganda instalasi di folder data.
// Penanda utama tetap user admin + settings installed_at di database;
// file ini bukti kedua di sisi filesystem. Dihapus saat reinstall bersih.
func (c Config) InstalledLockPath() string {
	return filepath.Join(c.DataDir, "installed.lock")
}

// WriteInstalledLock menulis penanda installed (izin 600, folder 700).
func (c Config) WriteInstalledLock(content string) error {
	if err := os.MkdirAll(c.DataDir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(c.InstalledLockPath(), []byte(content), 0o600)
}

// HasInstalledLock melaporkan file penanda installed ada.
func (c Config) HasInstalledLock() bool {
	_, err := os.Stat(c.InstalledLockPath())
	return err == nil
}

// RemoveInstalledLock menghapus penanda installed (reinstall bersih).
func (c Config) RemoveInstalledLock() error {
	err := os.Remove(c.InstalledLockPath())
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseEnvFile(t *testing.T) {
	vals := ParseEnvFile("# komentar\nDB_HOST=\"127.0.0.1\"\nDB_NAME='jugoblog'\nSITE_TITLE=Blog Saya\nRUSAK\n\n")
	if vals["DB_HOST"] != "127.0.0.1" || vals["DB_NAME"] != "jugoblog" || vals["SITE_TITLE"] != "Blog Saya" {
		t.Fatalf("parse salah: %v", vals)
	}
}

func TestWriteFileIzin600DanRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "config.env")
	vals := map[string]string{"INSTALLED": "1", "DB_PASSWORD": `p@ss "spasi" #hash`, "DB_NAME": "jugoblog"}
	if err := WriteFile(path, vals); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("izin config = %o, mau 600", info.Mode().Perm())
	}
	raw, _ := os.ReadFile(path)
	got := ParseEnvFile(string(raw))
	if got["DB_PASSWORD"] != vals["DB_PASSWORD"] || got["INSTALLED"] != "1" {
		t.Fatalf("round trip salah: %v", got)
	}
}

func TestEnvMenangAtasFileConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.env")
	if err := WriteFile(path, map[string]string{
		"INSTALLED": "1", "DB_HOST": "dari-file", "DB_NAME": "filedb",
		"DB_USER": "fileuser", "SITE_TITLE": "Judul File",
	}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JUGOBLOG_CONFIG", path)
	t.Setenv("DB_HOST", "dari-env")
	cfg := Load()
	if cfg.DBHost != "dari-env" {
		t.Fatalf("env harus menang, DBHost=%q", cfg.DBHost)
	}
	if cfg.DBName != "filedb" || cfg.SiteTitle != "Judul File" || !cfg.InstalledMarker {
		t.Fatalf("nilai file tidak terbaca: %+v", cfg)
	}
	if cfg.DBFromEnv {
		t.Fatal("DBFromEnv harus false bila hanya DB_HOST dari env")
	}
}

func TestBelumTerkonfigurasi(t *testing.T) {
	t.Setenv("JUGOBLOG_CONFIG", filepath.Join(t.TempDir(), "tidak-ada.env"))
	for _, k := range []string{"DB_HOST", "DB_NAME", "DB_USER"} {
		t.Setenv(k, "")
	}
	if Load().DBConfigured() {
		t.Fatal("tanpa config harus belum terkonfigurasi (mode installer)")
	}
}

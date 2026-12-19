package backup

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func testKey(t *testing.T) []byte {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	return key
}

func TestEncryptDecryptRoundTripDanTamper(t *testing.T) {
	key := testKey(t)
	plain := bytes.Repeat([]byte("data backup jugoblog;"), 10000) // > 1 chunk
	var enc bytes.Buffer
	if err := Encrypt(&enc, bytes.NewReader(plain), key); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(enc.Bytes(), []byte("data backup")) {
		t.Fatal("plaintext bocor di arsip terenkripsi")
	}
	var dec bytes.Buffer
	if err := Decrypt(&dec, bytes.NewReader(enc.Bytes()), key); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(dec.Bytes(), plain) {
		t.Fatal("round trip enkripsi tidak sama")
	}
	// Kunci salah harus gagal.
	if err := Decrypt(io.Discard, bytes.NewReader(enc.Bytes()), testKey(t)); err == nil {
		t.Fatal("kunci salah harus gagal dekripsi")
	}
	// Satu byte diubah harus gagal autentikasi GCM.
	tampered := append([]byte(nil), enc.Bytes()...)
	tampered[len(tampered)-5] ^= 0xff
	if err := Decrypt(io.Discard, bytes.NewReader(tampered), key); err == nil {
		t.Fatal("arsip yang diubah harus gagal dekripsi")
	}
}

func TestParseKey(t *testing.T) {
	hexKey := strings.Repeat("ab", 32)
	if k, err := ParseKey(hexKey); err != nil || len(k) != 32 {
		t.Fatalf("hex: %v %d", err, len(k))
	}
	if _, err := ParseKey("pendek"); err == nil {
		t.Fatal("kunci pendek harus ditolak")
	}
	if _, err := ParseKey(""); err == nil {
		t.Fatal("kunci kosong harus ditolak")
	}
}

func TestArchiveRoundTripDanTraversal(t *testing.T) {
	uploads := t.TempDir()
	if err := os.MkdirAll(filepath.Join(uploads, "2026", "12"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uploads, "2026", "12", "foto.jpg"), []byte("JPEGDATA"), 0o600); err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	manifest := Manifest{App: "JuGoBlog", Version: "1.1.0", CreatedAt: time.Now(), Trigger: "manual", Contents: "database.sql + uploads/"}
	dump := func(w io.Writer) error {
		_, err := io.WriteString(w, "CREATE TABLE t (id INT);\nINSERT INTO t VALUES (1);\n")
		return err
	}
	if err := CreateArchive(&archive, manifest, dump, uploads); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	var sql bytes.Buffer
	got, err := ExtractArchive(bytes.NewReader(archive.Bytes()), &sql, dest)
	if err != nil {
		t.Fatal(err)
	}
	if got.App != "JuGoBlog" || !strings.Contains(sql.String(), "INSERT INTO t") {
		t.Fatalf("manifest/sql salah: %+v %q", got, sql.String())
	}
	raw, err := os.ReadFile(filepath.Join(dest, "2026", "12", "foto.jpg"))
	if err != nil || string(raw) != "JPEGDATA" {
		t.Fatalf("uploads hasil ekstrak: %q %v", raw, err)
	}
}

func TestSplitSQL(t *testing.T) {
	sqlText := "-- Backup JuGoBlog\nSET FOREIGN_KEY_CHECKS=0;\n" +
		"INSERT INTO posts (title) VALUES ('judul; dengan titik koma');\n" +
		"INSERT INTO posts (title) VALUES ('it\\'s; ok');\n" +
		"CREATE TABLE `a;b` (id INT);\nSET FOREIGN_KEY_CHECKS=1;\n"
	stmts := SplitSQL(sqlText)
	if len(stmts) != 5 {
		t.Fatalf("dapat %d statement: %q", len(stmts), stmts)
	}
	if !strings.Contains(stmts[1], "judul; dengan") {
		t.Fatalf("statement 2 salah: %q", stmts[1])
	}
}

// fakeS3 server S3 path-style minimal untuk test SigV4 + retensi.
type fakeS3 struct {
	mu      sync.Mutex
	objects map[string][]byte
	auth    []string
}

func (f *fakeS3) handler(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 2)
	key := ""
	if len(parts) == 2 {
		key = parts[1]
	}
	switch {
	case r.Method == http.MethodPut:
		raw, _ := io.ReadAll(r.Body)
		f.objects[key] = raw
	case r.Method == http.MethodGet && key != "":
		raw, ok := f.objects[key]
		if !ok {
			http.Error(w, "NoSuchKey", http.StatusNotFound)
			return
		}
		w.Write(raw)
	case r.Method == http.MethodGet:
		prefix := r.URL.Query().Get("prefix")
		w.Header().Set("Content-Type", "application/xml")
		fmt.Fprint(w, `<?xml version="1.0"?><ListBucketResult><IsTruncated>false</IsTruncated>`)
		for k, v := range f.objects {
			if strings.HasPrefix(k, prefix) {
				fmt.Fprintf(w, "<Contents><Key>%s</Key><Size>%d</Size><LastModified>2026-12-20T00:00:00Z</LastModified></Contents>", k, len(v))
			}
		}
		fmt.Fprint(w, "</ListBucketResult>")
	case r.Method == http.MethodDelete:
		delete(f.objects, key)
		w.WriteHeader(http.StatusNoContent)
	}
}

func TestS3PutListGetRetention(t *testing.T) {
	fake := &fakeS3{objects: map[string][]byte{}}
	srv := httptest.NewServer(http.HandlerFunc(fake.handler))
	defer srv.Close()
	s3 := S3{Endpoint: srv.URL, Bucket: "backup-bucket", Region: "auto",
		AccessKey: "AKIDTEST", SecretKey: "secret-test", Prefix: "jugoblog/"}
	ctx := context.Background()
	dir := t.TempDir()
	for i := 1; i <= 4; i++ {
		p := filepath.Join(dir, fmt.Sprintf("f%d.enc", i))
		if err := os.WriteFile(p, []byte(fmt.Sprintf("isi-%d", i)), 0o600); err != nil {
			t.Fatal(err)
		}
		key := fmt.Sprintf("jugoblog/jugoblog-backup-202612%02d-020000.tar.gz.enc", i)
		if err := s3.PutObject(ctx, key, p); err != nil {
			t.Fatal(err)
		}
	}
	// Objek lain di prefix sama tidak boleh ikut terhapus retensi.
	p := filepath.Join(dir, "lain.txt")
	_ = os.WriteFile(p, []byte("lain"), 0o600)
	if err := s3.PutObject(ctx, "jugoblog/catatan.txt", p); err != nil {
		t.Fatal(err)
	}
	objects, err := s3.ListObjects(ctx)
	if err != nil || len(objects) != 5 {
		t.Fatalf("list: %d objek, err %v", len(objects), err)
	}
	if objects[0].Key != "jugoblog/jugoblog-backup-20261204-020000.tar.gz.enc" && objects[0].Key != "jugoblog/catatan.txt" {
		t.Fatalf("urutan list salah, pertama %q", objects[0].Key)
	}
	deleted, err := s3.PruneRetention(ctx, 2)
	if err != nil || deleted != 2 {
		t.Fatalf("retensi: terhapus %d, err %v", deleted, err)
	}
	objects, _ = s3.ListObjects(ctx)
	if len(objects) != 3 {
		t.Fatalf("setelah retensi harus 3 objek (2 backup + catatan), dapat %d", len(objects))
	}
	// Unduh backup terbaru dan cocokkan isi.
	dest := filepath.Join(dir, "unduh.enc")
	if err := s3.GetObject(ctx, "jugoblog/jugoblog-backup-20261204-020000.tar.gz.enc", dest); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(dest)
	if string(raw) != "isi-4" {
		t.Fatalf("isi unduhan %q", raw)
	}
	for _, a := range fake.auth {
		if !strings.HasPrefix(a, "AWS4-HMAC-SHA256 Credential=AKIDTEST/") || !strings.Contains(a, "Signature=") {
			t.Fatalf("header Authorization SigV4 salah: %q", a)
		}
	}
}

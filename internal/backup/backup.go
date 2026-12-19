// Package backup membuat arsip backup JuGoBlog (dump database +
// uploads) terenkripsi AES-256-GCM dan mengunggahnya ke object storage
// kompatibel S3 (AWS S3, Cloudflare R2, MinIO, Backblaze B2, dll)
// memakai Signature Version 4 murni standard library — tanpa SDK.
//
// Format arsip terenkripsi (.tar.gz.enc):
//
//	magic "JGBK1\n" + nonce-prefix acak 4 byte, lalu chunk berurutan:
//	[uint32 big-endian panjang sealed][sealed AES-GCM chunk 64 KiB]
//	nonce chunk i = prefix(4) || counter big-endian uint64(i)
//
// Setiap chunk terautentikasi GCM: arsip yang diubah/dipotong di
// tengah gagal didekripsi, bukan menghasilkan data setengah rusak.
package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	magic     = "JGBK1\n"
	chunkSize = 64 * 1024
)

// Manifest isi arsip, tanpa kredensial apa pun.
type Manifest struct {
	App       string    `json:"app"`
	Version   string    `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	Trigger   string    `json:"trigger"` // manual | terjadwal
	Contents  string    `json:"contents"`
}

// ParseKey membaca kunci enkripsi 32 byte dari base64 (std/raw/url)
// atau hex 64 karakter. Kunci tidak pernah dicetak oleh package ini.
func ParseKey(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, fmt.Errorf("kunci enkripsi backup kosong")
	}
	if len(s) == 64 {
		if b, err := hex.DecodeString(s); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding, base64.RawStdEncoding,
		base64.URLEncoding, base64.RawURLEncoding,
	} {
		if b, err := enc.DecodeString(s); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	return nil, fmt.Errorf("kunci enkripsi backup harus 32 byte (base64 atau hex 64 karakter)")
}

func gcm(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Encrypt menyalin src ke dst terenkripsi AES-256-GCM per chunk.
func Encrypt(dst io.Writer, src io.Reader, key []byte) error {
	aead, err := gcm(key)
	if err != nil {
		return err
	}
	prefix := make([]byte, 4)
	if _, err := rand.Read(prefix); err != nil {
		return err
	}
	if _, err := io.WriteString(dst, magic); err != nil {
		return err
	}
	if _, err := dst.Write(prefix); err != nil {
		return err
	}
	buf := make([]byte, chunkSize)
	var counter uint64
	for {
		n, rerr := io.ReadFull(src, buf)
		if n > 0 {
			nonce := make([]byte, 12)
			copy(nonce, prefix)
			binary.BigEndian.PutUint64(nonce[4:], counter)
			counter++
			sealed := aead.Seal(nil, nonce, buf[:n], nil)
			var lenBuf [4]byte
			binary.BigEndian.PutUint32(lenBuf[:], uint32(len(sealed)))
			if _, err := dst.Write(lenBuf[:]); err != nil {
				return err
			}
			if _, err := dst.Write(sealed); err != nil {
				return err
			}
		}
		if rerr == io.EOF || rerr == io.ErrUnexpectedEOF {
			return nil
		}
		if rerr != nil {
			return rerr
		}
	}
}

// Decrypt kebalikan Encrypt. Kunci salah / arsip diubah = error.
func Decrypt(dst io.Writer, src io.Reader, key []byte) error {
	aead, err := gcm(key)
	if err != nil {
		return err
	}
	head := make([]byte, len(magic)+4)
	if _, err := io.ReadFull(src, head); err != nil {
		return fmt.Errorf("arsip backup tidak terbaca: %w", err)
	}
	if string(head[:len(magic)]) != magic {
		return fmt.Errorf("arsip bukan backup terenkripsi JuGoBlog (magic tidak cocok)")
	}
	prefix := head[len(magic):]
	var counter uint64
	for {
		var lenBuf [4]byte
		_, rerr := io.ReadFull(src, lenBuf[:])
		if rerr == io.EOF {
			return nil
		}
		if rerr != nil {
			return fmt.Errorf("arsip backup terpotong: %w", rerr)
		}
		size := binary.BigEndian.Uint32(lenBuf[:])
		if size == 0 || size > chunkSize+64 {
			return fmt.Errorf("arsip backup rusak: ukuran chunk tidak wajar")
		}
		sealed := make([]byte, size)
		if _, err := io.ReadFull(src, sealed); err != nil {
			return fmt.Errorf("arsip backup terpotong: %w", err)
		}
		nonce := make([]byte, 12)
		copy(nonce, prefix)
		binary.BigEndian.PutUint64(nonce[4:], counter)
		counter++
		plain, err := aead.Open(nil, nonce, sealed, nil)
		if err != nil {
			return fmt.Errorf("dekripsi backup gagal (kunci salah atau arsip diubah): %w", err)
		}
		if _, err := dst.Write(plain); err != nil {
			return err
		}
	}
}

// CreateArchive menulis tar.gz berisi manifest.json, database.sql
// (dari dump), dan uploads/ (dari uploadsDir; folder tidak ada =
// uploads kosong, bukan kegagalan). Symlink dilewati.
func CreateArchive(dst io.Writer, manifest Manifest, dump func(io.Writer) error, uploadsDir string) error {
	gz := gzip.NewWriter(dst)
	tw := tar.NewWriter(gz)
	write := func(name string, content []byte) error {
		hdr := &tar.Header{Name: name, Mode: 0o600, Size: int64(len(content)), ModTime: manifest.CreatedAt}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		_, err := tw.Write(content)
		return err
	}
	manifestJSON, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	if err := write("manifest.json", manifestJSON); err != nil {
		return err
	}
	// Dump ke buffer dulu: ukuran harus diketahui untuk header tar.
	var sql bytes.Buffer
	if err := dump(&sql); err != nil {
		return fmt.Errorf("dump database: %w", err)
	}
	if sql.Len() == 0 {
		return fmt.Errorf("dump database kosong")
	}
	if err := write("database.sql", sql.Bytes()); err != nil {
		return err
	}
	if uploadsDir != "" {
		if _, err := os.Stat(uploadsDir); err == nil {
			err = filepath.WalkDir(uploadsDir, func(p string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				rel, err := filepath.Rel(uploadsDir, p)
				if err != nil || rel == "." {
					return err
				}
				if d.Type()&fs.ModeSymlink != 0 {
					return nil // jangan ikuti symlink keluar folder uploads
				}
				name := "uploads/" + filepath.ToSlash(rel)
				if d.IsDir() {
					return tw.WriteHeader(&tar.Header{Name: name + "/", Mode: 0o700, Typeflag: tar.TypeDir, ModTime: manifest.CreatedAt})
				}
				info, err := d.Info()
				if err != nil {
					return err
				}
				if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: info.Size(), ModTime: info.ModTime()}); err != nil {
					return err
				}
				f, err := os.Open(p)
				if err != nil {
					return err
				}
				defer f.Close()
				_, err = io.Copy(tw, f)
				return err
			})
			if err != nil {
				return fmt.Errorf("arsip uploads: %w", err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

// ExtractArchive membuka tar.gz hasil CreateArchive: database.sql
// ditulis ke sqlOut, uploads/ diekstrak ke uploadsDest. Path yang
// keluar folder tujuan (../, absolut, symlink) ditolak.
func ExtractArchive(src io.Reader, sqlOut io.Writer, uploadsDest string) (Manifest, error) {
	var manifest Manifest
	gz, err := gzip.NewReader(src)
	if err != nil {
		return manifest, fmt.Errorf("arsip bukan gzip valid: %w", err)
	}
	tr := tar.NewReader(gz)
	foundSQL := false
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return manifest, fmt.Errorf("arsip tar rusak: %w", err)
		}
		name := path.Clean("/" + hdr.Name) // paksa relatif
		switch {
		case name == "/manifest.json":
			raw, err := io.ReadAll(io.LimitReader(tr, 64*1024))
			if err != nil {
				return manifest, err
			}
			if err := json.Unmarshal(raw, &manifest); err != nil {
				return manifest, fmt.Errorf("manifest backup rusak: %w", err)
			}
		case name == "/database.sql":
			if _, err := io.Copy(sqlOut, tr); err != nil {
				return manifest, err
			}
			foundSQL = true
		case strings.HasPrefix(name, "/uploads/"):
			rel := strings.TrimPrefix(name, "/uploads/")
			if rel == "" || rel == "." {
				continue
			}
			dest := filepath.Join(uploadsDest, filepath.FromSlash(rel))
			if !strings.HasPrefix(dest, filepath.Clean(uploadsDest)+string(os.PathSeparator)) {
				return manifest, fmt.Errorf("path uploads di arsip berbahaya: %q", hdr.Name)
			}
			if hdr.Typeflag == tar.TypeDir {
				if err := os.MkdirAll(dest, 0o700); err != nil {
					return manifest, err
				}
				continue
			}
			if hdr.Typeflag != tar.TypeReg {
				continue // symlink/device dll tidak diekstrak
			}
			if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
				return manifest, err
			}
			f, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
			if err != nil {
				return manifest, err
			}
			if _, err := io.Copy(f, tr); err != nil {
				f.Close()
				return manifest, err
			}
			if err := f.Close(); err != nil {
				return manifest, err
			}
		default:
			// Entri tak dikenal dilewati, bukan diekstrak sembarangan.
		}
	}
	if manifest.App != "JuGoBlog" {
		return manifest, fmt.Errorf("manifest bukan backup JuGoBlog")
	}
	if !foundSQL {
		return manifest, fmt.Errorf("arsip tidak berisi database.sql")
	}
	return manifest, nil
}

// SplitSQL memecah dump SQL menjadi statement per titik koma di luar
// string/komentar. Cukup untuk dump hasil DumpDatabase JuGoBlog
// (INSERT dengan literal ter-quote, DDL tanpa delimiter khusus).
func SplitSQL(sqlText string) []string {
	var out []string
	var cur strings.Builder
	inSingle, inDouble, inBacktick, inLineComment := false, false, false, false
	runes := []rune(sqlText)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		next := rune(0)
		if i+1 < len(runes) {
			next = runes[i+1]
		}
		switch {
		case inLineComment:
			if c == '\n' {
				inLineComment = false
				cur.WriteRune(c)
			}
		case inSingle:
			cur.WriteRune(c)
			if c == '\\' && next != 0 {
				cur.WriteRune(next)
				i++
			} else if c == '\'' && next == '\'' {
				cur.WriteRune(next)
				i++
			} else if c == '\'' {
				inSingle = false
			}
		case inDouble:
			cur.WriteRune(c)
			if c == '\\' && next != 0 {
				cur.WriteRune(next)
				i++
			} else if c == '"' {
				inDouble = false
			}
		case inBacktick:
			cur.WriteRune(c)
			if c == '`' {
				inBacktick = false
			}
		default:
			switch {
			case c == '\'':
				inSingle = true
				cur.WriteRune(c)
			case c == '"':
				inDouble = true
				cur.WriteRune(c)
			case c == '`':
				inBacktick = true
				cur.WriteRune(c)
			case c == '-' && next == '-' && (i+2 >= len(runes) || runes[i+2] == ' ' || runes[i+2] == '\n'):
				inLineComment = true
			case c == ';':
				if stmt := strings.TrimSpace(cur.String()); stmt != "" {
					out = append(out, stmt)
				}
				cur.Reset()
			default:
				cur.WriteRune(c)
			}
		}
	}
	if stmt := strings.TrimSpace(cur.String()); stmt != "" {
		out = append(out, stmt)
	}
	return out
}

// --- Klien S3-compatible (SigV4, path-style) ---

// S3 konfigurasi object storage. Secret tidak pernah dicetak.
type S3 struct {
	Endpoint  string // mis. https://s3.ap-southeast-1.amazonaws.com atau https://<account>.r2.cloudflarestorage.com
	Bucket    string
	Region    string // mis. ap-southeast-1; R2 pakai "auto"
	AccessKey string
	SecretKey string
	Prefix    string // mis. jugoblog/
	Client    *http.Client
}

func (s S3) Configured() bool {
	return s.Endpoint != "" && s.Bucket != "" && s.AccessKey != "" && s.SecretKey != ""
}

func (s S3) httpClient() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return &http.Client{Timeout: 10 * time.Minute}
}

// Object satu entri hasil list.
type Object struct {
	Key          string
	Size         int64
	LastModified time.Time
}

func (s S3) sign(req *http.Request, payloadHash string) {
	now := time.Now().UTC()
	region := s.Region
	if region == "" {
		region = "us-east-1"
	}
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalHeaders := "host:" + req.URL.Host + "\n" +
		"x-amz-content-sha256:" + payloadHash + "\n" +
		"x-amz-date:" + amzDate + "\n"
	canonicalURI := req.URL.EscapedPath()
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalRequest := strings.Join([]string{
		req.Method, canonicalURI, req.URL.RawQuery,
		canonicalHeaders, signedHeaders, payloadHash,
	}, "\n")
	scope := dateStamp + "/" + region + "/s3/aws4_request"
	hash := sha256.Sum256([]byte(canonicalRequest))
	stringToSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + hex.EncodeToString(hash[:])
	hmacSHA := func(key []byte, data string) []byte {
		h := hmac.New(sha256.New, key)
		h.Write([]byte(data))
		return h.Sum(nil)
	}
	kDate := hmacSHA([]byte("AWS4"+s.SecretKey), dateStamp)
	kRegion := hmacSHA(kDate, region)
	kService := hmacSHA(kRegion, "s3")
	kSigning := hmacSHA(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA(kSigning, stringToSign))
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+s.AccessKey+"/"+scope+
		", SignedHeaders="+signedHeaders+", Signature="+signature)
}

func (s S3) objectURL(key string) string {
	return strings.TrimRight(s.Endpoint, "/") + "/" + s.Bucket + "/" +
		strings.ReplaceAll(url.PathEscape(key), "%2F", "/")
}

func (s S3) do(ctx context.Context, method, rawURL string, body io.Reader, size int64, payloadHash string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return nil, err
	}
	if size >= 0 {
		req.ContentLength = size
	}
	s.sign(req, payloadHash)
	resp, err := s.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		return nil, fmt.Errorf("object storage %s %s: HTTP %d %s",
			method, s.Bucket, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return resp, nil
}

// PutObject mengunggah file lokal (hash dihitung dari file yang sama).
func (s S3) PutObject(ctx context.Context, key, filePath string) error {
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	resp, err := s.do(ctx, http.MethodPut, s.objectURL(key), f, info.Size(), hex.EncodeToString(h.Sum(nil)))
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

// GetObject mengunduh objek ke file lokal (izin 600).
func (s S3) GetObject(ctx context.Context, key, filePath string) error {
	emptyHash := sha256.Sum256(nil)
	resp, err := s.do(ctx, http.MethodGet, s.objectURL(key), nil, 0, hex.EncodeToString(emptyHash[:]))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	f, err := os.OpenFile(filePath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

type listResult struct {
	Contents []struct {
		Key          string    `xml:"Key"`
		Size         int64     `xml:"Size"`
		LastModified time.Time `xml:"LastModified"`
	} `xml:"Contents"`
	IsTruncated           bool   `xml:"IsTruncated"`
	NextContinuationToken string `xml:"NextContinuationToken"`
}

// ListObjects daftar objek di bawah prefix, urut terbaru dulu.
func (s S3) ListObjects(ctx context.Context) ([]Object, error) {
	emptyHash := sha256.Sum256(nil)
	var out []Object
	token := ""
	for {
		q := url.Values{}
		q.Set("list-type", "2")
		q.Set("prefix", s.Prefix)
		if token != "" {
			q.Set("continuation-token", token)
		}
		// Query harus ter-encode kanonik SigV4: urut kunci, encode ketat.
		rawURL := strings.TrimRight(s.Endpoint, "/") + "/" + s.Bucket + "?" + canonicalQuery(q)
		resp, err := s.do(ctx, http.MethodGet, rawURL, nil, 0, hex.EncodeToString(emptyHash[:]))
		if err != nil {
			return nil, err
		}
		var result listResult
		err = xml.NewDecoder(resp.Body).Decode(&result)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("respons list object storage tidak terbaca: %w", err)
		}
		for _, c := range result.Contents {
			out = append(out, Object{Key: c.Key, Size: c.Size, LastModified: c.LastModified})
		}
		if !result.IsTruncated || result.NextContinuationToken == "" {
			break
		}
		token = result.NextContinuationToken
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key > out[j].Key })
	return out, nil
}

func canonicalQuery(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		for _, v := range q[k] {
			parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(v))
		}
	}
	return strings.Join(parts, "&")
}

// DeleteObject menghapus satu objek.
func (s S3) DeleteObject(ctx context.Context, key string) error {
	emptyHash := sha256.Sum256(nil)
	resp, err := s.do(ctx, http.MethodDelete, s.objectURL(key), nil, 0, hex.EncodeToString(emptyHash[:]))
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

// PruneRetention menyisakan keep objek backup terbaru (nama berkunci
// timestamp, urut leksikografis = kronologis) dan menghapus sisanya.
// Hanya objek berawalan prefix + "jugoblog-backup-" yang disentuh.
func (s S3) PruneRetention(ctx context.Context, keep int) (int, error) {
	if keep <= 0 {
		return 0, nil
	}
	objects, err := s.ListObjects(ctx)
	if err != nil {
		return 0, err
	}
	var backups []Object
	for _, o := range objects {
		if strings.HasPrefix(o.Key, s.Prefix+"jugoblog-backup-") {
			backups = append(backups, o)
		}
	}
	// ListObjects sudah urut key menurun = terbaru dulu.
	deleted := 0
	for _, o := range backups[min(keep, len(backups)):] {
		if err := s.DeleteObject(ctx, o.Key); err != nil {
			return deleted, err
		}
		deleted++
	}
	return deleted, nil
}

// Package totp mengimplementasikan TOTP RFC 6238 (berbasis HOTP
// RFC 4226) murni dengan standard library Go: HMAC-SHA1, periode 30
// detik, 6 digit, jendela toleransi ±1 langkah. QR code otpauth
// dibuat server-side memakai github.com/skip2/go-qrcode (lisensi
// MIT), tanpa CDN dan tanpa JavaScript.
package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

const (
	// Period adalah langkah waktu TOTP dalam detik (standar RFC 6238).
	Period = 30
	// Digits adalah jumlah digit kode.
	Digits = 6
	// SecretBytes: secret 160-bit sesuai rekomendasi RFC 4226.
	SecretBytes = 20
)

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

// GenerateSecret membuat secret acak 160-bit dari crypto/rand,
// dikembalikan sebagai base32 huruf besar tanpa padding (32 karakter).
func GenerateSecret() (string, error) {
	b := make([]byte, SecretBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base32NoPad.EncodeToString(b), nil
}

// DecodeSecret mengurai secret base32 (boleh ada spasi/huruf kecil).
func DecodeSecret(secret string) ([]byte, error) {
	s := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(secret), " ", ""))
	s = strings.TrimRight(s, "=")
	if s == "" {
		return nil, fmt.Errorf("secret kosong")
	}
	return base32NoPad.DecodeString(s)
}

// CodeAtCounter menghitung kode HOTP untuk satu counter (RFC 4226).
func CodeAtCounter(secret []byte, counter uint64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)
	mac := hmac.New(sha1.New, secret)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := (uint32(sum[offset])&0x7f)<<24 |
		(uint32(sum[offset+1])&0xff)<<16 |
		(uint32(sum[offset+2])&0xff)<<8 |
		(uint32(sum[offset+3]) & 0xff)
	return fmt.Sprintf("%06d", value%1_000_000)
}

// CounterAt mengembalikan counter TOTP untuk satu waktu.
func CounterAt(t time.Time) uint64 {
	return uint64(t.Unix() / Period)
}

// Code menghitung kode TOTP secret pada waktu t.
func Code(secret string, t time.Time) (string, error) {
	raw, err := DecodeSecret(secret)
	if err != nil {
		return "", err
	}
	return CodeAtCounter(raw, CounterAt(t)), nil
}

// Verify memeriksa kode terhadap secret pada waktu now dengan jendela
// ±1 langkah (toleransi jam authenticator yang sedikit meleset).
// Perbandingan constant-time. Mengembalikan counter yang cocok supaya
// pemanggil bisa menolak replay kode yang sama (counter <= terakhir).
func Verify(secret, code string, now time.Time) (uint64, bool) {
	raw, err := DecodeSecret(secret)
	if err != nil {
		return 0, false
	}
	code = strings.TrimSpace(code)
	if len(code) != Digits {
		return 0, false
	}
	for _, c := range code {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	current := CounterAt(now)
	for _, delta := range []int64{-1, 0, 1} {
		counter := uint64(int64(current) + delta)
		expected := CodeAtCounter(raw, counter)
		if subtle.ConstantTimeCompare([]byte(expected), []byte(code)) == 1 {
			return counter, true
		}
	}
	return 0, false
}

// OTPAuthURL membangun URL otpauth:// untuk aplikasi authenticator.
func OTPAuthURL(issuer, account, secret string) string {
	label := url.PathEscape(issuer) + ":" + url.PathEscape(account)
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// QRPNG me-render QR code otpauth sebagai PNG (server-side, tanpa CDN).
func QRPNG(otpauthURL string, size int) ([]byte, error) {
	qr, err := qrcode.New(otpauthURL, qrcode.Medium)
	if err != nil {
		return nil, err
	}
	return qr.PNG(size)
}

// --- Kode pemulihan -------------------------------------------------

// recoveryAlphabet 32 karakter tanpa yang mirip (0/O, 1/I) supaya
// mudah dibaca dan diketik ulang dari catatan kertas.
const recoveryAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// RecoveryCodeCount adalah jumlah kode pemulihan per aktivasi.
const RecoveryCodeCount = 10

// GenerateRecoveryCodes membuat kode pemulihan format XXXX-XXXX-XXXX
// dari crypto/rand. Hanya hash-nya yang boleh disimpan di database.
func GenerateRecoveryCodes(n int) ([]string, error) {
	codes := make([]string, 0, n)
	for len(codes) < n {
		raw := make([]byte, 12)
		if _, err := rand.Read(raw); err != nil {
			return nil, err
		}
		var sb strings.Builder
		for i, b := range raw {
			if i > 0 && i%4 == 0 {
				sb.WriteByte('-')
			}
			// Alphabet tepat 32 karakter: 5 bit terbawah merata.
			sb.WriteByte(recoveryAlphabet[b&31])
		}
		codes = append(codes, sb.String())
	}
	return codes, nil
}

// NormalizeRecoveryCode menyeragamkan masukan user: huruf besar,
// tanpa strip/spasi.
func NormalizeRecoveryCode(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	code = strings.ReplaceAll(code, "-", "")
	code = strings.ReplaceAll(code, " ", "")
	return code
}

// RecoveryCodeHash adalah hash SHA-256 hex dari kode ternormalisasi,
// yang disimpan di tabel totp_recovery_codes.
func RecoveryCodeHash(code string) string {
	sum := sha256.Sum256([]byte(NormalizeRecoveryCode(code)))
	return hex.EncodeToString(sum[:])
}

// LooksLikeRecoveryCode membedakan masukan kode pemulihan dari kode
// TOTP 6 digit.
func LooksLikeRecoveryCode(code string) bool {
	return len(NormalizeRecoveryCode(code)) > Digits
}

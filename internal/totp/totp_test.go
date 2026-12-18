package totp

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// Secret uji RFC: ASCII "12345678901234567890".
const rfcSecretB32 = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"

func TestHOTPVectorRFC4226(t *testing.T) {
	raw, err := DecodeSecret(rfcSecretB32)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "12345678901234567890" {
		t.Fatalf("decode secret RFC salah: %q", raw)
	}
	// Appendix D RFC 4226, counter 0..9.
	want := []string{"755224", "287082", "359152", "969429", "338314",
		"254676", "287922", "162583", "399871", "520489"}
	for counter, code := range want {
		if got := CodeAtCounter(raw, uint64(counter)); got != code {
			t.Errorf("counter %d: dapat %s, mau %s", counter, got, code)
		}
	}
}

func TestTOTPVectorRFC6238(t *testing.T) {
	// Appendix B RFC 6238 (SHA1, 8 digit); 6 digit adalah 6 terakhir.
	cases := []struct {
		unix int64
		code string
	}{
		{59, "287082"},
		{1111111109, "081804"},
		{1111111111, "050471"},
		{1234567890, "005924"},
		{2000000000, "279037"},
		{20000000000, "353130"},
	}
	for _, c := range cases {
		got, err := Code(rfcSecretB32, time.Unix(c.unix, 0))
		if err != nil {
			t.Fatal(err)
		}
		if got != c.code {
			t.Errorf("unix %d: dapat %s, mau %s", c.unix, got, c.code)
		}
	}
}

func TestVerifyWindow(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	codeNow, _ := Code(rfcSecretB32, now)
	counter, ok := Verify(rfcSecretB32, codeNow, now)
	if !ok || counter != CounterAt(now) {
		t.Fatalf("kode sekarang ditolak: counter=%d ok=%v", counter, ok)
	}
	// Kode langkah sebelumnya dan berikutnya diterima (jendela ±1),
	// dan counter yang cocok dilaporkan untuk anti-replay.
	codePrev, _ := Code(rfcSecretB32, now.Add(-Period*time.Second))
	if counter, ok := Verify(rfcSecretB32, codePrev, now); !ok || counter != CounterAt(now)-1 {
		t.Errorf("kode -1 langkah: counter=%d ok=%v", counter, ok)
	}
	codeNext, _ := Code(rfcSecretB32, now.Add(Period*time.Second))
	if counter, ok := Verify(rfcSecretB32, codeNext, now); !ok || counter != CounterAt(now)+1 {
		t.Errorf("kode +1 langkah: counter=%d ok=%v", counter, ok)
	}
	// Di luar jendela ditolak.
	codeFar, _ := Code(rfcSecretB32, now.Add(3*Period*time.Second))
	if _, ok := Verify(rfcSecretB32, codeFar, now); ok {
		t.Error("kode +3 langkah seharusnya ditolak")
	}
	for _, bad := range []string{"", "12345", "1234567", "abcdef", "000000"} {
		if bad == codeNow {
			continue
		}
		if _, ok := Verify(rfcSecretB32, bad, now); ok {
			t.Errorf("kode %q seharusnya ditolak", bad)
		}
	}
}

func TestGenerateSecret(t *testing.T) {
	a, err := GenerateSecret()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := GenerateSecret()
	if len(a) != 32 {
		t.Errorf("panjang secret %d, mau 32 (160-bit base32)", len(a))
	}
	if a == b {
		t.Error("dua secret acak tidak boleh sama")
	}
	raw, err := DecodeSecret(a)
	if err != nil || len(raw) != SecretBytes {
		t.Errorf("secret tidak ter-decode ke %d byte: %v", SecretBytes, err)
	}
}

func TestRecoveryCodes(t *testing.T) {
	codes, err := GenerateRecoveryCodes(RecoveryCodeCount)
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != 10 {
		t.Fatalf("jumlah kode %d, mau 10", len(codes))
	}
	seen := map[string]bool{}
	for _, code := range codes {
		if len(code) != 14 || code[4] != '-' || code[9] != '-' {
			t.Errorf("format kode %q bukan XXXX-XXXX-XXXX", code)
		}
		if seen[code] {
			t.Errorf("kode duplikat %q", code)
		}
		seen[code] = true
		// Hash stabil terhadap strip/spasi/huruf kecil.
		h := RecoveryCodeHash(code)
		if len(h) != 64 {
			t.Errorf("hash %q bukan SHA-256 hex", h)
		}
		if RecoveryCodeHash(strings.ToLower(strings.ReplaceAll(code, "-", " "))) != h {
			t.Errorf("hash kode %q tidak stabil terhadap normalisasi", code)
		}
		if !LooksLikeRecoveryCode(code) {
			t.Errorf("%q tidak dikenali sebagai kode pemulihan", code)
		}
	}
	if LooksLikeRecoveryCode("123456") {
		t.Error("kode 6 digit bukan kode pemulihan")
	}
}

func TestOTPAuthURLDanQR(t *testing.T) {
	u := OTPAuthURL("JuGoBlog", "admin", rfcSecretB32)
	for _, want := range []string{"otpauth://totp/JuGoBlog:admin?",
		"secret=" + rfcSecretB32, "issuer=JuGoBlog", "algorithm=SHA1",
		"digits=6", "period=30"} {
		if !strings.Contains(u, want) {
			t.Errorf("URL %q tidak mengandung %q", u, want)
		}
	}
	png, err := QRPNG(u, 256)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(png, []byte("\x89PNG\r\n\x1a\n")) {
		t.Error("keluaran QR bukan PNG (magic bytes salah)")
	}
	if len(png) < 500 {
		t.Errorf("PNG QR mencurigakan kecil: %d byte", len(png))
	}
}

package translate_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/junandia/jugoblog/internal/translate"
)

// mockProvider menerjemahkan kata per kata dari kamus kecil.
type mockProvider struct {
	dict   map[string]string
	max    int
	calls  []string
	failOn string
}

func (m *mockProvider) Name() string { return "mock" }
func (m *mockProvider) MaxChunkBytes() int {
	if m.max > 0 {
		return m.max
	}
	return 450
}
func (m *mockProvider) Translate(_ context.Context, text, _, _ string) (string, error) {
	m.calls = append(m.calls, text)
	if m.failOn != "" && strings.Contains(text, m.failOn) {
		return "", errMock
	}
	words := strings.Fields(text)
	for i, w := range words {
		if t, ok := m.dict[strings.ToLower(w)]; ok {
			words[i] = t
		}
	}
	return strings.Join(words, " "), nil
}

var errMock = &mockError{"provider mati"}

type mockError struct{ s string }

func (e *mockError) Error() string { return e.s }

func TestTranslateHTMLPreservesStructure(t *testing.T) {
	p := &mockProvider{dict: map[string]string{
		"halo": "hello", "dunia": "world", "klik": "click", "di": "here",
		"sini": "now", "judul": "title",
	}}
	in := `<h2>Judul</h2><p>Halo <strong>dunia</strong>, <a href="https://example.com/x?y=1" title="Halo">klik di sini</a>.</p>` +
		`<p><img src="/uploads/foto.jpg" alt="Halo dunia"></p>` +
		`<pre><code>halo dunia</code></pre><script>var halo = "dunia";</script>`
	out, err := translate.TranslateHTML(context.Background(), p, in, "id", "en")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<h2>title</h2>`,
		`<strong>world</strong>`,
		`href="https://example.com/x?y=1"`,
		`title="Halo"`, // atribut tidak diterjemahkan
		`src="/uploads/foto.jpg"`,
		`alt="Halo dunia"`, // atribut tidak diterjemahkan
		`<code>halo dunia</code>`,
		`var halo = "dunia";`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output tidak mengandung %q\noutput: %s", want, out)
		}
	}
	if strings.Contains(out, "<p>Halo") {
		t.Errorf("teks paragraf belum diterjemahkan: %s", out)
	}
}

func TestTranslateHTMLPropagatesError(t *testing.T) {
	p := &mockProvider{dict: map[string]string{}, failOn: "gagal"}
	_, err := translate.TranslateHTML(context.Background(), p, "<p>ini gagal total</p>", "id", "en")
	if err == nil {
		t.Fatal("error provider harus diteruskan, bukan draft setengah jadi")
	}
}

func TestChunkText(t *testing.T) {
	long := strings.Repeat("Kalimat pertama yang cukup panjang untuk diuji. ", 40) +
		"\n\n" + strings.Repeat("kata ", 200) + strings.Repeat("x", 1000)
	chunks := translate.ChunkText(long, 450)
	if len(chunks) < 3 {
		t.Fatalf("chunk terlalu sedikit: %d", len(chunks))
	}
	for i, c := range chunks {
		if len(c) > 450 {
			t.Errorf("chunk %d = %d byte > 450", i, len(c))
		}
	}
	if strings.Join(chunks, "") != long {
		t.Error("gabungan chunk harus sama persis dengan teks asal")
	}
	if got := translate.ChunkText("pendek", 450); len(got) != 1 || got[0] != "pendek" {
		t.Errorf("teks pendek: %v", got)
	}
}

func TestTranslateTextChunksAndKeepsSpace(t *testing.T) {
	p := &mockProvider{dict: map[string]string{"halo": "hello"}, max: 20}
	in := "  " + strings.Repeat("halo dunia. ", 10)
	out, err := translate.TranslateText(context.Background(), p, in, "id", "en")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "  hello") {
		t.Errorf("whitespace tepi hilang: %q", out[:20])
	}
	if strings.Contains(out, "halo") {
		t.Errorf("masih ada teks belum diterjemahkan: %q", out)
	}
	for _, c := range p.calls {
		if len(c) > 20 {
			t.Errorf("panggilan provider %d byte > batas 20: %q", len(c), c)
		}
	}
}

func TestNewValidation(t *testing.T) {
	for _, cfg := range []translate.Config{
		{Provider: "libretranslate"},
		{Provider: "libretranslate", LibreURL: "bukan-url"},
		{Provider: "deepl"},
		{Provider: "google"},
		{Provider: "ngawur"},
	} {
		if _, err := translate.New(cfg); err == nil {
			t.Errorf("config %+v harus error", cfg)
		}
	}
	p, err := translate.New(translate.Config{})
	if err != nil || p.Name() != "mymemory" {
		t.Errorf("default harus mymemory: %v %v", p, err)
	}
}

func TestMyMemoryProvider(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		json.NewEncoder(w).Encode(map[string]any{
			"responseData":   map[string]string{"translatedText": "Hello world"},
			"responseStatus": 200,
		})
	}))
	defer srv.Close()
	p, err := translate.New(translate.Config{MyMemoryBase: srv.URL, MyMemoryEmail: "a@b.id"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Translate(context.Background(), "Halo dunia", "id", "en")
	if err != nil || out != "Hello world" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if !strings.Contains(gotQuery, "langpair=id%7Cen") || !strings.Contains(gotQuery, "de=a%40b.id") {
		t.Errorf("query salah: %s", gotQuery)
	}
}

func TestMyMemoryQuotaError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"responseData":    map[string]string{"translatedText": "YOU USED ALL AVAILABLE FREE TRANSLATIONS FOR TODAY"},
			"responseStatus":  403,
			"responseDetails": "QUOTA FINISHED",
			"quotaFinished":   true,
		})
	}))
	defer srv.Close()
	p, _ := translate.New(translate.Config{MyMemoryBase: srv.URL})
	_, err := p.Translate(context.Background(), "Halo", "id", "en")
	if err == nil || !strings.Contains(err.Error(), "kuota") {
		t.Fatalf("error kuota diharapkan, dapat: %v", err)
	}
}

func TestLibreTranslateProvider(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/translate" {
			t.Errorf("path %s", r.URL.Path)
		}
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		if body["source"] != "id" || body["target"] != "en" || body["q"] != "Halo" {
			t.Errorf("body salah: %v", body)
		}
		json.NewEncoder(w).Encode(map[string]string{"translatedText": "Hello"})
	}))
	defer srv.Close()
	p, err := translate.New(translate.Config{Provider: "libretranslate", LibreURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Translate(context.Background(), "Halo", "id", "en")
	if err != nil || out != "Hello" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestDeepLProvider(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "DeepL-Auth-Key rahasia-test" {
			t.Errorf("auth header salah")
		}
		raw, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(raw), "source_lang=ID") || !strings.Contains(string(raw), "target_lang=EN") {
			t.Errorf("form salah: %s", raw)
		}
		json.NewEncoder(w).Encode(map[string]any{
			"translations": []map[string]string{{"text": "Hello"}},
		})
	}))
	defer srv.Close()
	p, err := translate.New(translate.Config{Provider: "deepl", DeepLKey: "rahasia-test", DeepLBase: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Translate(context.Background(), "Halo", "id", "en")
	if err != nil || out != "Hello" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestGoogleProviderAndKeyNotInError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{"translations": []map[string]string{{"translatedText": "Hello &amp; welcome"}}},
		})
	}))
	p, err := translate.New(translate.Config{Provider: "google", GoogleKey: "kunci-rahasia-test", GoogleBase: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Translate(context.Background(), "Halo", "id", "en")
	if err != nil || out != "Hello & welcome" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	srv.Close() // sekarang jaringan gagal; key tidak boleh bocor di error
	_, err = p.Translate(context.Background(), "Halo", "id", "en")
	if err == nil {
		t.Fatal("harus error setelah server mati")
	}
	if strings.Contains(err.Error(), "kunci-rahasia-test") {
		t.Fatalf("API key bocor di pesan error: %v", err)
	}
}

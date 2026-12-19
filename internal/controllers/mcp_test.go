package controllers

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/views"
)

func mcpTestApp(t *testing.T) *App {
	t.Helper()
	v, err := views.New()
	if err != nil {
		t.Fatal(err)
	}
	return NewApp(v, models.NewStore(nil), config.Config{SiteURL: "https://blog.example.com", SiteTitle: "Uji"})
}

func rpcCall(t *testing.T, app *App, p mcpPrincipal, msg string) map[string]any {
	t.Helper()
	resp, ok := app.HandleMCPMessage(context.Background(), p, []byte(msg))
	if !ok {
		t.Fatalf("tidak ada respons untuk %s", msg)
	}
	var out map[string]any
	if err := json.Unmarshal(resp, &out); err != nil {
		t.Fatalf("respons bukan JSON: %s", resp)
	}
	return out
}

func TestMCPInitializeToolsPrompts(t *testing.T) {
	app := mcpTestApp(t)
	p := mcpPrincipal{TokenID: 1, TokenName: "uji", Scopes: "site:read,posts:read",
		User: models.User{ID: 1, Username: "admin", Role: models.RoleAdmin, IsActive: true}}

	init := rpcCall(t, app, p, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"uji","version":"1"}}}`)
	result := init["result"].(map[string]any)
	if result["protocolVersion"] != "2025-06-18" {
		t.Fatalf("protocolVersion = %v", result["protocolVersion"])
	}
	if result["serverInfo"].(map[string]any)["name"] != "jugoblog" {
		t.Fatalf("serverInfo = %v", result["serverInfo"])
	}
	// Versi tak dikenal dinegosiasi ke versi utama server.
	init2 := rpcCall(t, app, p, `{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"1999-01-01"}}`)
	if init2["result"].(map[string]any)["protocolVersion"] != mcpProtocolVersion {
		t.Fatalf("negosiasi versi gagal: %v", init2)
	}
	// Notifikasi tidak dibalas.
	if _, ok := app.HandleMCPMessage(context.Background(), p,
		[]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)); ok {
		t.Fatal("notifikasi seharusnya tidak dibalas")
	}
	tools := rpcCall(t, app, p, `{"jsonrpc":"2.0","id":3,"method":"tools/list"}`)
	list := tools["result"].(map[string]any)["tools"].([]any)
	if len(list) < 25 {
		t.Fatalf("tools hanya %d", len(list))
	}
	names := map[string]bool{}
	for _, item := range list {
		tool := item.(map[string]any)
		names[tool["name"].(string)] = true
		if tool["inputSchema"] == nil || tool["description"] == "" {
			t.Fatalf("tool tanpa schema/deskripsi: %v", tool)
		}
	}
	for _, want := range []string{"site_info", "posts_create", "posts_publish", "comments_moderate",
		"media_upload", "analytics_summary", "redirects_create", "newsletter_summary"} {
		if !names[want] {
			t.Errorf("tool %s hilang", want)
		}
	}
	prompts := rpcCall(t, app, p, `{"jsonrpc":"2.0","id":4,"method":"prompts/list"}`)
	if len(prompts["result"].(map[string]any)["prompts"].([]any)) != 3 {
		t.Fatalf("prompts = %v", prompts)
	}
	got := rpcCall(t, app, p, `{"jsonrpc":"2.0","id":5,"method":"prompts/get","params":{"name":"tulis_artikel","arguments":{"topik":"kopi"}}}`)
	if !strings.Contains(got["result"].(map[string]any)["messages"].([]any)[0].(map[string]any)["content"].(map[string]any)["text"].(string), "kopi") {
		t.Fatalf("prompt get = %v", got)
	}
	guide := rpcCall(t, app, p, `{"jsonrpc":"2.0","id":6,"method":"resources/read","params":{"uri":"jugoblog://guide/writing"}}`)
	if !strings.Contains(guide["result"].(map[string]any)["contents"].([]any)[0].(map[string]any)["text"].(string), "draft") {
		t.Fatalf("resource guide = %v", guide)
	}
	unknown := rpcCall(t, app, p, `{"jsonrpc":"2.0","id":7,"method":"tidak/ada"}`)
	if unknown["error"].(map[string]any)["code"].(float64) != -32601 {
		t.Fatalf("method tak dikenal = %v", unknown)
	}
}

func TestMCPReadOnlyTokenCannotWrite(t *testing.T) {
	app := mcpTestApp(t)
	p := mcpPrincipal{TokenID: 2, TokenName: "readonly", Scopes: "site:read,posts:read",
		User: models.User{ID: 1, Username: "admin", Role: models.RoleAdmin, IsActive: true}}
	resp := rpcCall(t, app, p, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"posts_create","arguments":{"title":"X","content":"<p>x</p>"}}}`)
	result := resp["result"].(map[string]any)
	if result["isError"] != true {
		t.Fatalf("token read-only bisa menulis: %v", resp)
	}
	text := result["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(text, "posts:write") {
		t.Fatalf("pesan scope tidak jelas: %s", text)
	}
	// Tool destruktif ditandai annotations.
	for _, tool := range mcpTools() {
		if strings.HasSuffix(tool.Name, "_delete") && !tool.Destructive {
			t.Errorf("tool %s harus destructive", tool.Name)
		}
		if tool.Scope == "" {
			t.Errorf("tool %s tanpa scope", tool.Name)
		}
	}
	if NormalizeScopes([]string{"posts:read", "jahat", "posts:read", "comments:write"}) != "comments:write,posts:read" {
		t.Fatal("NormalizeScopes salah")
	}
}

package controllers

// Server MCP (Model Context Protocol) JuGoBlog: agent AI bisa
// mengelola blog lewat tools/resources/prompts standar MCP.
//
// Transport:
//   - Streamable HTTP di POST /mcp (stateless, jawaban JSON;
//     GET/DELETE dijawab 405 karena tidak ada stream server->client).
//     Autentikasi Bearer token API ber-scope yang sama dengan REST
//     API v1, terikat user pemilik (RBAC admin/editor/author).
//   - stdio lewat subcommand `jugoblog mcp` (lihat cmd/jugoblog):
//     mode proxy ke JUGOBLOG_URL + JUGOBLOG_TOKEN, atau mode langsung
//     ke database dari config/env dengan token yang sama.
//
// Protokol: JSON-RPC 2.0, initialize/notifications/initialized,
// ping, tools/list, tools/call, resources/list, resources/read,
// resources/templates/list, prompts/list, prompts/get.
// Versi protokol yang didukung: 2025-06-18 (utama), 2025-03-26,
// 2024-11-05, 2025-11-25 (negosiasi mengembalikan versi klien bila
// dikenal, selain itu 2025-06-18).

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/version"
)

const mcpProtocolVersion = "2025-06-18"

var mcpSupportedVersions = map[string]bool{
	"2024-11-05": true, "2025-03-26": true,
	"2025-06-18": true, "2025-11-25": true,
}

const (
	mcpMaxBodyBytes   = 8 << 20 // media base64 maks ~5 MB file
	mcpRateLimit      = 120     // request per menit per token
	mcpWriteRateLimit = 60      // tools/call tulis per menit per token
)

// mcpPrincipal identitas pemanggil MCP (token + user pemilik).
type mcpPrincipal struct {
	TokenID   int64
	TokenName string
	Scopes    string
	User      models.User
	Transport string // http | stdio
	IP        string
}

func (p mcpPrincipal) hasScope(scope string) bool {
	return models.HasScope(p.Scopes, scope)
}

// mcpLimiter rate limit sederhana per token (jendela geser 1 menit).
type mcpLimiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

func (l *mcpLimiter) allow(key string, limit int) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.hits == nil {
		l.hits = map[string][]time.Time{}
	}
	cutoff := now.Add(-time.Minute)
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= limit {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	return true
}

var globalMCPLimiter = &mcpLimiter{}

// --- JSON-RPC ---

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func rpcResult(id json.RawMessage, result any) rpcResponse {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	return rpcResponse{JSONRPC: "2.0", ID: id, Result: result}
}

func rpcErr(id json.RawMessage, code int, msg string) rpcResponse {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	return rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: msg}}
}

// HandleMCPMessage memproses satu pesan JSON-RPC MCP. Mengembalikan
// (respons, true) atau (kosong, false) untuk notifikasi.
func (a *App) HandleMCPMessage(ctx context.Context, p mcpPrincipal, raw []byte) ([]byte, bool) {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		b, _ := json.Marshal(rpcErr(nil, -32700, "parse error: JSON tidak valid"))
		return b, true
	}
	isNotification := len(req.ID) == 0
	respond := func(resp rpcResponse) ([]byte, bool) {
		if isNotification {
			return nil, false
		}
		b, _ := json.Marshal(resp)
		return b, true
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		return respond(rpcErr(req.ID, -32600, "invalid request: wajib JSON-RPC 2.0 dengan method"))
	}
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(req.Params, &params)
		negotiated := mcpProtocolVersion
		if mcpSupportedVersions[params.ProtocolVersion] {
			negotiated = params.ProtocolVersion
		}
		return respond(rpcResult(req.ID, map[string]any{
			"protocolVersion": negotiated,
			"capabilities": map[string]any{
				"tools":     map[string]any{"listChanged": false},
				"resources": map[string]any{"subscribe": false, "listChanged": false},
				"prompts":   map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{
				"name": "jugoblog", "title": "JuGoBlog MCP",
				"version": version.Current(),
			},
			"instructions": "JuGoBlog CMS MCP. Mulai dari site_info dan posts_list. " +
				"Artikel baru sebaiknya draft dulu (posts_create status=draft), periksa, baru posts_publish. " +
				"Konten HTML disanitasi server. Aksi destruktif (delete) ditandai annotations.destructiveHint. " +
				"Scope token menentukan izin; token read-only tidak bisa menulis.",
		}))
	case "notifications/initialized", "notifications/cancelled":
		return nil, false
	case "ping":
		return respond(rpcResult(req.ID, map[string]any{}))
	case "tools/list":
		return respond(rpcResult(req.ID, map[string]any{"tools": mcpToolDefinitions()}))
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || params.Name == "" {
			return respond(rpcErr(req.ID, -32602, "invalid params: name wajib"))
		}
		result := a.callMCPTool(ctx, p, params.Name, params.Arguments)
		return respond(rpcResult(req.ID, result))
	case "resources/list":
		resources, err := a.mcpResources(ctx, p)
		if err != nil {
			return respond(rpcErr(req.ID, -32603, err.Error()))
		}
		return respond(rpcResult(req.ID, map[string]any{"resources": resources}))
	case "resources/templates/list":
		return respond(rpcResult(req.ID, map[string]any{"resourceTemplates": []map[string]any{
			{"uriTemplate": "jugoblog://posts/{id}", "name": "Artikel JuGoBlog", "mimeType": "application/json",
				"description": "Satu artikel berdasarkan id (butuh scope posts:read)"},
			{"uriTemplate": "jugoblog://comments/{status}", "name": "Komentar per status", "mimeType": "application/json",
				"description": "Komentar pending/approved/spam (butuh scope comments:read)"},
		}}))
	case "resources/read":
		var params struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || params.URI == "" {
			return respond(rpcErr(req.ID, -32602, "invalid params: uri wajib"))
		}
		contents, err := a.mcpReadResource(ctx, p, params.URI)
		if err != nil {
			return respond(rpcErr(req.ID, -32002, err.Error()))
		}
		return respond(rpcResult(req.ID, map[string]any{"contents": contents}))
	case "prompts/list":
		return respond(rpcResult(req.ID, map[string]any{"prompts": mcpPromptDefinitions()}))
	case "prompts/get":
		var params struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || params.Name == "" {
			return respond(rpcErr(req.ID, -32602, "invalid params: name wajib"))
		}
		prompt, err := a.mcpGetPrompt(ctx, p, params.Name, params.Arguments)
		if err != nil {
			return respond(rpcErr(req.ID, -32602, err.Error()))
		}
		return respond(rpcResult(req.ID, prompt))
	default:
		if strings.HasPrefix(req.Method, "notifications/") {
			return nil, false
		}
		return respond(rpcErr(req.ID, -32601, "method tidak dikenal: "+req.Method))
	}
}

// authenticateMCPToken memverifikasi token mentah -> principal.
func (a *App) authenticateMCPToken(ctx context.Context, token, transport, ip string) (mcpPrincipal, bool) {
	if token == "" || a.Store == nil || a.Store.DB == nil {
		return mcpPrincipal{}, false
	}
	principal, ok := a.Store.APITokenPrincipal(ctx, TokenHash(token))
	if !ok {
		return mcpPrincipal{}, false
	}
	return mcpPrincipal{
		TokenID: principal.Token.ID, TokenName: principal.Token.Name,
		Scopes: principal.Token.Scopes, User: principal.User,
		Transport: transport, IP: ip,
	}, true
}

// MCPHTTP endpoint Streamable HTTP: POST /mcp.
// Stateless: tidak menerbitkan Mcp-Session-Id; GET/DELETE 405.
func (a *App) MCPHTTP(w http.ResponseWriter, r *http.Request) {
	// Perlindungan DNS rebinding: Origin (bila dikirim browser)
	// harus se-host dengan situs atau localhost.
	if origin := r.Header.Get("Origin"); origin != "" {
		if !a.mcpOriginAllowed(origin) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "origin tidak diizinkan"})
			return
		}
	}
	if v := r.Header.Get("MCP-Protocol-Version"); v != "" && !mcpSupportedVersions[v] {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "MCP-Protocol-Version tidak didukung: " + v})
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{
			"error": "endpoint MCP stateless: gunakan POST JSON-RPC (GET stream tidak disediakan)"})
		return
	}
	token := bearerToken(r)
	p, ok := a.authenticateMCPToken(r.Context(), token, "http", clientIP(r))
	if !ok {
		w.Header().Set("WWW-Authenticate", `Bearer realm="jugoblog-mcp"`)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "token API tidak valid atau dicabut"})
		return
	}
	if !globalMCPLimiter.allow(fmt.Sprintf("mcp:%d", p.TokenID), mcpRateLimit) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "rate limit MCP tercapai, coba lagi sebentar"})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, mcpMaxBodyBytes))
	if err != nil {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "body MCP terlalu besar"})
		return
	}
	resp, hasResp := a.HandleMCPMessage(r.Context(), p, body)
	if !hasResp {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("MCP-Protocol-Version", mcpProtocolVersion)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(resp)
}

func (a *App) mcpOriginAllowed(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return true
	}
	site, err := url.Parse(a.Cfg.SiteURL)
	return err == nil && strings.EqualFold(host, site.Hostname())
}

func bearerToken(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	return ""
}

// ServeMCPStdio menjalankan MCP transport stdio: satu pesan JSON-RPC
// per baris di stdin/stdout. Log hanya boleh ke stderr (pemanggil).
func (a *App) ServeMCPStdio(ctx context.Context, token string, in io.Reader, out io.Writer) error {
	p, ok := a.authenticateMCPToken(ctx, token, "stdio", "")
	if !ok {
		return fmt.Errorf("token MCP tidak valid/dicabut, atau database belum tersambung (set JUGOBLOG_TOKEN dan config database, atau JUGOBLOG_URL untuk mode proxy)")
	}
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64<<10), mcpMaxBodyBytes)
	enc := bufio.NewWriter(out)
	defer enc.Flush()
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if !globalMCPLimiter.allow(fmt.Sprintf("mcp:%d", p.TokenID), mcpRateLimit) {
			resp, _ := json.Marshal(rpcErr(nil, -32000, "rate limit MCP tercapai"))
			_, _ = enc.Write(append(resp, '\n'))
			_ = enc.Flush()
			continue
		}
		resp, hasResp := a.HandleMCPMessage(ctx, p, []byte(line))
		if !hasResp {
			continue
		}
		_, _ = enc.Write(append(resp, '\n'))
		if err := enc.Flush(); err != nil {
			return err
		}
	}
	return scanner.Err()
}

// auditMCP mencatat aksi MCP ke audit log tanpa isi argumen/token.
func (a *App) auditMCP(ctx context.Context, p mcpPrincipal, tool, objectType string, objectID int64, label, details string) {
	if a.Store == nil || a.Store.DB == nil {
		return
	}
	username := p.User.Username
	if username == "" {
		username = "mcp"
	}
	_ = a.Store.InsertAudit(ctx, models.AuditEntry{
		UserID: p.User.ID, Username: truncate(username, 60),
		Action: truncate("mcp."+tool, 60), ObjectType: truncate(objectType, 40),
		ObjectID: objectID, ObjectLabel: truncate(label, 255),
		IPAddress: truncate(p.IP, 45),
		Details:   truncate("via MCP "+p.Transport+" token:"+p.TokenName+" "+details, 1000),
	})
}

package claudecode

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
)

// Tool is provider-independent JSON Schema, carried over MCP.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}
type ToolResult struct {
	Content []Text `json:"content"`
	IsError bool   `json:"isError,omitempty"`
}
type Text struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func Reply(text string, failed bool) ToolResult { return ToolResult{[]Text{{"text", text}}, failed} }

// bridge implements the small stateless MCP subset needed here. No resources,
// prompts, sampling, or host execution are offered. Calls are serialized because
// the checker and task workspace must not race each other.
type bridge struct {
	ctx   context.Context
	token string
	tools []Tool
	call  func(context.Context, string, json.RawMessage) ToolResult
	mu    sync.Mutex
}

func (b *bridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+b.token || r.Header.Get("Origin") != "" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Method  string          `json:"method"`
		Params  json.RawMessage `json:"params"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	if err := dec.Decode(&req); err != nil || req.JSONRPC != "2.0" {
		http.Error(w, "invalid JSON-RPC request", 400)
		return
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		http.Error(w, "extra JSON data", 400)
		return
	}
	if len(req.ID) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	var result any
	var rpcErr any
	switch req.Method {
	case "initialize":
		// Compatibility handshake for MCP clients predating stateless 2026 MCP.
		result = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]string{"name": "apg", "version": "0.1.0"}}
	case "ping":
		result = map[string]any{}
	case "tools/list":
		result = map[string]any{"tools": b.tools}
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if json.Unmarshal(req.Params, &p) != nil || p.Name == "" {
			rpcErr = map[string]any{"code": -32602, "message": "invalid tool parameters"}
			break
		}
		known := false
		for _, t := range b.tools {
			if t.Name == p.Name {
				known = true
				break
			}
		}
		if !known {
			result = Reply("unknown tool", true)
			break
		}
		b.mu.Lock()
		if b.ctx.Err() != nil {
			result = Reply("run stopped", true)
		} else {
			ctx, cancel := context.WithCancel(b.ctx)
			stop := context.AfterFunc(r.Context(), cancel)
			result = b.call(ctx, p.Name, p.Arguments)
			stop()
			cancel()
		}
		b.mu.Unlock()
	default:
		rpcErr = map[string]any{"code": -32601, "message": "method not found"}
	}
	w.Header().Set("Content-Type", "application/json")
	response := map[string]any{"jsonrpc": "2.0", "id": req.ID}
	if rpcErr != nil {
		response["error"] = rpcErr
	} else {
		response["result"] = result
	}
	_ = json.NewEncoder(w).Encode(response)
}

func startBridge(ctx context.Context, tools []Tool, call func(context.Context, string, json.RawMessage) ToolResult) (string, string, func(), error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return "", "", nil, err
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", "", nil, err
	}
	bctx, cancel := context.WithCancel(ctx)
	b := &bridge{ctx: bctx, token: hex.EncodeToString(secret), tools: tools, call: call}
	server := &http.Server{Handler: b, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, IdleTimeout: 10 * time.Second}
	go func() { _ = server.Serve(listener) }()
	closeBridge := func() { cancel(); _ = server.Close(); b.mu.Lock(); b.mu.Unlock() }
	return "http://" + listener.Addr().String() + "/mcp", b.token, closeBridge, nil
}

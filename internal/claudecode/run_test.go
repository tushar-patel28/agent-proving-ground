package claudecode

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBridge(t *testing.T) {
	calls := 0
	b := &bridge{ctx: context.Background(), token: "test-token", tools: []Tool{{Name: "read_file"}}, call: func(_ context.Context, name string, raw json.RawMessage) ToolResult {
		calls++
		return Reply("file content", false)
	}}
	request := func(body, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://127.0.0.1/mcp", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		b.ServeHTTP(w, r)
		return w
	}
	call := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read_file","arguments":{"path":"/workspace/a"}}}`
	if w := request(call, "wrong"); w.Code != 403 || calls != 0 {
		t.Fatalf("unauthorized request executed: %d %d", w.Code, calls)
	}
	if w := request(call, "test-token"); w.Code != 200 || calls != 1 || !strings.Contains(w.Body.String(), "file content") {
		t.Fatalf("tool response: %s", w.Body.String())
	}
	if w := request(strings.Replace(call, "read_file", "Bash", 1), "test-token"); calls != 1 || !strings.Contains(w.Body.String(), "unknown tool") {
		t.Fatal("unknown tool executed")
	}
	w := request(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, "test-token")
	if !strings.Contains(w.Body.String(), "read_file") {
		t.Fatal(w.Body.String())
	}
	if w := request(call+` {}`, "test-token"); w.Code != 400 || calls != 1 {
		t.Fatal("extra data accepted")
	}
}

func TestEnvironmentAndArguments(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "test-key-do-not-record")
	t.Setenv("ANTHROPIC_BASE_URL", "https://unexpected.invalid")
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "test-token")
	for _, auth := range []string{"login", "api-key"} {
		env := strings.Join(environment(auth), "\n")
		if strings.Contains(env, "unexpected.invalid") || strings.Contains(env, "test-token") {
			t.Fatal("provider/auth override leaked")
		}
		if strings.Contains(env, "test-key-do-not-record") != (auth == "api-key") {
			t.Fatal("wrong authentication path")
		}
		args := arguments(Config{Auth: auth, MaxTurns: 3, MaxCostUSD: .5}, "config.json")
		joined := strings.Join(args, "|")
		for _, part := range []string{"--tools||", "--strict-mcp-config", "--permission-mode|dontAsk", "--max-turns|3", "--no-session-persistence"} {
			if !strings.Contains(joined, part) {
				t.Fatalf("missing %s", part)
			}
		}
		if strings.Contains(joined, "bypassPermissions") || strings.Contains(joined, "test-key") {
			t.Fatal("unsafe args")
		}
	}
}

// A real subprocess exercises EOF, exit status, streaming, and cancellation.
// It is a fixture executable, not a model run.
func fakeCLI(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "claude-fixture")
	content := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo 'fixture 1'; exit 0; fi\n" + body
	if err := os.WriteFile(p, []byte(content), 0700); err != nil {
		t.Fatal(err)
	}
	return p
}
func TestRunStream(t *testing.T) {
	cases := []struct {
		name, body string
		wantErr    bool
	}{
		{"success", "printf '%s\\n' '{\"type\":\"system\",\"subtype\":\"init\",\"model\":\"fixture\",\"session_id\":\"session\"}' '{\"type\":\"assistant\",\"message\":{\"content\":[{\"type\":\"thinking\",\"thinking\":\"private-fixture\"}]}}' '{\"type\":\"result\",\"subtype\":\"success\",\"num_turns\":2,\"total_cost_usd\":0.03}'\n", false},
		{"missing result", "echo '{\"type\":\"assistant\"}'", true},
		{"malformed", "echo invalid-json", true},
		{"error result", "echo '{\"type\":\"result\",\"subtype\":\"error_during_execution\",\"is_error\":true}'", true},
		{"nonzero", "echo '{\"type\":\"result\",\"subtype\":\"success\"}'; exit 2", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var events bytes.Buffer
			cfg := Config{Binary: fakeCLI(t, tc.body), Auth: "login", MaxTurns: 3, MaxCostUSD: .5, Event: func(e Event) error { return json.NewEncoder(&events).Encode(e) }}
			res, err := Run(context.Background(), cfg)
			if (err != nil) != tc.wantErr {
				t.Fatalf("result %+v, err %v", res, err)
			}
			if strings.Contains(events.String(), "private-fixture") {
				t.Fatal("raw private content was retained")
			}
			if !tc.wantErr && (res.Turns != 2 || res.CostUSD != .03 || res.Model != "fixture") {
				t.Fatalf("metadata %+v", res)
			}
		})
	}
}
func TestRunCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := Run(ctx, Config{Binary: fakeCLI(t, "sleep 30"), Auth: "login", MaxTurns: 3, MaxCostUSD: .5})
	if err != context.DeadlineExceeded || time.Since(start) > 3*time.Second {
		t.Fatalf("cancellation: %v after %s", err, time.Since(start))
	}
}
func TestJournalFailureStopsRun(t *testing.T) {
	_, err := Run(context.Background(), Config{Binary: fakeCLI(t, "echo '{\"type\":\"assistant\"}'; sleep 30"), Auth: "login", MaxTurns: 3, MaxCostUSD: .5, Event: func(Event) error { return fmt.Errorf("disk full") }})
	if err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("%v", err)
	}
}

func TestToolInventory(t *testing.T) {
	expected := []Tool{{Name: "read_file"}}
	for _, actual := range [][]string{nil, {"Bash", "mcp__apg__read_file"}, {"mcp__other__write"}} {
		if checkTools(actual, expected) == nil {
			t.Fatalf("accepted %v", actual)
		}
	}
	if err := checkTools([]string{"mcp__apg__read_file", "EndConversation"}, expected); err != nil {
		t.Fatal(err)
	}
}

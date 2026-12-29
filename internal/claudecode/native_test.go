package claudecode

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNativeToolsAreNotReplaced(t *testing.T) {
	args := strings.Join(NativeArgs(Config{MaxTurns: 10, MaxCostUSD: .5}, "bypassPermissions"), " ")
	for _, bad := range []string{"--tools", "--bare", "--mcp-config", "--restricted", "--append-system-prompt"} {
		if strings.Contains(args, bad) {
			t.Fatal("native mode changes tool environment", bad)
		}
	}
	if !strings.Contains(args, "--permission-mode bypassPermissions") {
		t.Fatal(args)
	}
}
func TestDecodeNativeOmitsThinkingAndRedactsKey(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "fixture-secret")
	raw := []byte(`{"type":"assistant","parent_tool_use_id":"parent","message":{"content":[{"type":"thinking","thinking":"PRIVATE"},{"type":"tool_use","id":"tool-1","name":"Bash","input":{"command":"echo fixture-secret"}}]}}`)
	event, obs, err := decodeNative(raw)
	if err != nil || len(obs) != 1 || obs[0].Name != "Bash" || obs[0].ParentID != "parent" {
		t.Fatalf("%+v %v", obs, err)
	}
	b, _ := json.Marshal([]any{event, obs})
	if strings.Contains(string(b), "PRIVATE") || strings.Contains(string(b), "fixture-secret") {
		t.Fatal("private content leaked")
	}
	_, result, err := decodeNative([]byte(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"tool-1","content":"done","is_error":false}]}}`))
	if err != nil || len(result) != 1 || result[0].ID != "tool-1" {
		t.Fatalf("%+v %v", result, err)
	}
}

func TestNativeResultErrorIncludesSafeDiagnostic(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "fixture-secret")
	err := nativeResultError(Event{Subtype: "success", IsError: true},
		[]byte(`{"result":"API Error: fixture-secret sk-ant-private123 unavailable"}`))
	if !strings.Contains(err.Error(), "API Error:") || strings.Contains(err.Error(), "fixture-secret") ||
		strings.Contains(err.Error(), "sk-ant-private123") {
		t.Fatal(err)
	}
}

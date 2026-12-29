package codexcli

import (
	"strings"
	"testing"
)

func TestDecodeReportedItemsWithoutInventingDetail(t *testing.T) {
	for _, tc := range []struct {
		raw, kind, name, input string
		error                  bool
	}{
		{`{"type":"item.started","item":{"id":"a","type":"command_execution","command":"pytest -q","status":"in_progress"}}`, "tool_use", "command_execution", "pytest -q", false},
		{`{"type":"item.completed","item":{"id":"a","type":"command_execution","command":"pytest -q","aggregated_output":"1 failed","exit_code":1,"status":"failed"}}`, "tool_result", "command_execution", "pytest -q", true},
		{`{"type":"item.completed","item":{"id":"b","type":"file_change","status":"completed","changes":[{"path":"calc/ops.py","kind":"update"}]}}`, "tool_result", "file_change", "update:calc/ops.py", false},
		{`{"type":"item.started","item":{"id":"c","type":"mcp_tool_call","server":"demo","tool":"lookup"}}`, "tool_use", "mcp_tool_call", "demo/lookup", false},
	} {
		e, obs, err := Decode([]byte(tc.raw))
		if err != nil || obs == nil || obs.Kind != tc.kind || obs.Name != tc.name || obs.Input != tc.input || obs.IsError != tc.error || e.ID == "" {
			t.Fatalf("%s: event %+v observation %+v error %v", tc.raw, e, obs, err)
		}
	}
	e, obs, err := Decode([]byte(`{"type":"item.completed","item":{"id":"r","type":"reasoning","text":"private reasoning"}}`))
	if err != nil || obs != nil || strings.Contains(e.Text, "private") {
		t.Fatalf("reasoning leaked: %+v %+v %v", e, obs, err)
	}
	if _, _, err := Decode([]byte(`{"type":"item.started","item":{}}`)); err == nil {
		t.Fatal("accepted malformed item")
	}
}

func TestArgsAndRedaction(t *testing.T) {
	args := strings.Join(Args(Config{Model: "test-model"}), " ")
	for _, want := range []string{"exec --json", "--sandbox danger-full-access", "--ephemeral", "--ignore-user-config", "--model test-model"} {
		if !strings.Contains(args, want) {
			t.Errorf("missing %q in %q", want, args)
		}
	}
	t.Setenv("OPENAI_API_KEY", "sk-fixture-123456789012")
	if got := safeText("output sk-fixture-123456789012"); strings.Contains(got, "fixture") {
		t.Errorf("secret leaked: %s", got)
	}
	if got := safeText(`{"access_token":"short-secret","refresh_token":"another-secret"}`); strings.Contains(got, "secret") {
		t.Errorf("auth field leaked: %s", got)
	}
	if got := safeText("eyJabc.def.ghi"); strings.Contains(got, "eyJ") {
		t.Errorf("JWT leaked: %s", got)
	}
}

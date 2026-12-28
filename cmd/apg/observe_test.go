package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestObservedProjectAndHookLifecycle(t *testing.T) {
	project := t.TempDir()
	dataDir := t.TempDir()
	settingsDir := filepath.Join(project, ".claude")
	if err := os.Mkdir(settingsDir, 0700); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(settingsDir, "settings.local.json")
	if err := os.WriteFile(settings, []byte(`{"model":"sonnet","hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"other-hook"}]}]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := attachObservedProject(project, dataDir, "/tmp/apg"); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Model string                       `json:"model"`
		Hooks map[string][]json.RawMessage `json:"hooks"`
	}
	if err := json.Unmarshal(b, &config); err != nil {
		t.Fatal(err)
	}
	if config.Model != "sonnet" || len(config.Hooks["SessionStart"]) != 2 || len(config.Hooks["PostToolUse"]) != 1 || len(config.Hooks["PostToolUseFailure"]) != 1 || len(config.Hooks["SessionEnd"]) != 1 {
		t.Fatalf("settings not preserved or hooks duplicated: %+v", config)
	}
	for _, input := range []string{
		`{"session_id":"session-one","cwd":"` + project + `","hook_event_name":"SessionStart"}`,
		`{"session_id":"session-one","cwd":"` + project + `","hook_event_name":"PostToolUse","tool_name":"Bash","tool_use_id":"tool-1","tool_input":{"command":"echo sk-ant-secret"},"tool_response":"done"}`,
		`{"session_id":"session-one","cwd":"` + project + `","hook_event_name":"SessionEnd","reason":"other"}`,
	} {
		if err := recordObserved(dataDir, project, strings.NewReader(input)); err != nil {
			t.Fatal(err)
		}
	}
	sessions, err := listObserved(dataDir)
	if err != nil || len(sessions) != 1 || !sessions[0].Ended {
		t.Fatalf("sessions %+v, %v", sessions, err)
	}
	s, err := readObserved(dataDir, sessions[0].ID, true)
	if err != nil || len(s.Events) != 3 || s.Events[1].Tool != "Bash" || strings.Contains(s.Events[1].Input, "sk-ant-secret") {
		t.Fatalf("detail %+v, %v", s, err)
	}
	if s.Events[0].ID == "" || s.Events[1].ParentID != s.Events[0].ID || s.Events[2].ParentID != s.Events[0].ID {
		t.Fatalf("missing session parent links: %+v", s.Events)
	}
	if _, err := os.Stat(filepath.Join(dataDir, s.ID, "events.jsonl")); err != nil {
		t.Fatalf("shared event journal missing: %v", err)
	}
	if _, err := readObserved(dataDir, "../escape", true); err == nil {
		t.Fatal("accepted path traversal")
	}
	if err := recordObserved(dataDir, project, strings.NewReader(`{"session_id":"bad","cwd":"/tmp","hook_event_name":"PostToolUse","tool_name":"Bash"}`)); err == nil {
		t.Fatal("accepted event from outside project")
	}
}

func TestObservedSessionChangesAreFrozenAndExcludePreexistingEdits(t *testing.T) {
	project := t.TempDir()
	dataDir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.email", "apg@example.invalid"}, {"config", "user.name", "APG fixture"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = project
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, b)
		}
	}
	path := filepath.Join(project, "file.txt")
	if err := os.WriteFile(path, []byte("before\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "file.txt"}, {"commit", "-qm", "fixture"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = project
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, b)
		}
	}
	if err := os.WriteFile(path, []byte("preexisting\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "old-untracked.txt"), []byte("already here\n"), 0600); err != nil {
		t.Fatal(err)
	}
	hook := func(event string) {
		t.Helper()
		input, err := json.Marshal(map[string]string{"session_id": "snapshot-fixture", "cwd": project, "hook_event_name": event, "tool_name": "Edit"})
		if err != nil {
			t.Fatal(err)
		}
		if err := recordObserved(dataDir, project, strings.NewReader(string(input))); err != nil {
			t.Fatal(err)
		}
	}
	hook("SessionStart")
	if err := os.WriteFile(path, []byte("after\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "new-untracked.txt"), []byte("new\n"), 0600); err != nil {
		t.Fatal(err)
	}
	hook("PostToolUse")
	hook("SessionEnd")
	s, err := readObserved(dataDir, observedID("snapshot-fixture"), true)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Ended || !strings.Contains(s.Patch, "-preexisting") || !strings.Contains(s.Patch, "+after") || strings.Contains(s.Patch, "-before") {
		t.Fatalf("session diff: %s", s.Patch)
	}
	if !strings.Contains(strings.Join(s.Changes, "\n"), "new-untracked.txt") || strings.Contains(strings.Join(s.Changes, "\n"), "old-untracked.txt") {
		t.Fatalf("changes: %v", s.Changes)
	}
	if len(s.Events[1].Changes) == 0 {
		t.Fatal("missing tool checkpoint")
	}
	if err := os.WriteFile(path, []byte("later edit\n"), 0600); err != nil {
		t.Fatal(err)
	}
	again, err := readObserved(dataDir, s.ID, true)
	if err != nil || again.Patch != s.Patch {
		t.Fatal("ended session drifted with later workspace edits")
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != "later edit\n" {
		t.Fatal("observer changed the project")
	}
}

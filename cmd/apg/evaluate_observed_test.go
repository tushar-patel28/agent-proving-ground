package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tushar-patel28/agent-proving-ground/internal/sandbox"
)

func TestObservedEvaluationRequiresCompleteFrozenFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "answer.py"), []byte("value = 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := observedSnapshot{Complete: true, Files: map[string]snapshotFile{"answer.py": {Hash: hashBytes([]byte("value = 2\n")), Tracked: true, Copied: true}}}
	if err := verifyObservedFiles(s, dir); err != nil {
		t.Fatal(err)
	}
	s.Files["answer.py"] = snapshotFile{Hash: hashBytes([]byte("value = 2\n")), Tracked: false, Copied: false}
	if err := verifyObservedFiles(s, dir); err == nil {
		t.Fatal("accepted untracked content that was not retained")
	}
	s.Files["answer.py"] = snapshotFile{Hash: hashBytes([]byte("value = 2\n")), Tracked: true, Copied: true}
	if err := os.WriteFile(filepath.Join(dir, "answer.py"), []byte("changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := verifyObservedFiles(s, dir); err == nil {
		t.Fatal("accepted changed frozen content")
	}
	s.Complete = false
	if err := verifyObservedFiles(s, dir); err == nil {
		t.Fatal("accepted incomplete capture")
	}
}

func TestObservedSnapshotExcludesCollectorSettings(t *testing.T) {
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "answer.py"), []byte("value = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "answer.py"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = project
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, output)
		}
	}
	if err := os.MkdirAll(filepath.Join(project, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".claude", "settings.local.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := captureWorkspace(project, t.TempDir(), "start", true)
	if err != nil || !s.Complete || len(s.Files) != 1 {
		t.Fatalf("collector settings affected capture: %+v %v", s, err)
	}
}

func TestObservedEvaluationOnDocker(t *testing.T) {
	if testing.Short() {
		t.Skip("requires Docker evaluator image")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := sandbox.ImageID(ctx, "apg-sandbox:dev"); err != nil {
		t.Skip(err)
	}
	tasks := t.TempDir()
	makeTask(t, tasks, "001-example", "001-example")
	tk, err := findTask(tasks, "001")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tk.Repo, "answer.py"), []byte("value = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "answer.py"), []byte("value = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "answer.py"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = project
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, output)
		}
	}
	observedDir := t.TempDir()
	for _, event := range []string{"SessionStart", "SessionEnd"} {
		if event == "SessionEnd" {
			if err := os.WriteFile(filepath.Join(project, "answer.py"), []byte("value = 2\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		input := `{"session_id":"evaluation-fixture","cwd":"` + project + `","hook_event_name":"` + event + `"}`
		if err := recordObserved(observedDir, project, strings.NewReader(input)); err != nil {
			t.Fatal(err)
		}
	}
	id := observedID("evaluation-fixture")
	r, err := evaluateObserved(ctx, id, "001", tasks, observedDir, "")
	if err != nil || r.Source != "observed" || r.Verdict != "PASS" {
		t.Fatalf("observed check: %+v %v", r, err)
	}
	stored, err := listEvaluationRecords(observedDir, id)
	if err != nil || len(stored) != 1 || stored[0].ID != r.ID {
		t.Fatalf("stored observed findings: %+v %v", stored, err)
	}
}

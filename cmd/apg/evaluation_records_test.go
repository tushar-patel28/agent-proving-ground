package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

func TestEvaluationVersionsAndIndependentFindings(t *testing.T) {
	tasks := t.TempDir()
	makeTask(t, tasks, "001-example", "001-example")
	tk, err := findTask(tasks, "001")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tk.Repo, "answer.py"), []byte("value = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	snapshot := t.TempDir()
	if err := os.WriteFile(filepath.Join(snapshot, "answer.py"), []byte("value = 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := newEvaluationManifest(tk, tasks, snapshot, "run-one")
	if err != nil {
		t.Fatal(err)
	}
	firstCheck := []byte("exit 0\n")
	pass := 0
	first, err := newEvaluationRecord(m, firstCheck, "sha256:image-one", true, trace.Check{Ran: true, ExitCode: &pass}, nil, trace.VerdictPass, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	if err := saveEvaluationRecord(out, first, firstCheck); err != nil {
		t.Fatal(err)
	}
	if err := saveEvaluationRecord(out, first, firstCheck); err == nil {
		t.Fatal("overwrote a historical evaluation")
	}
	secondCheck := []byte("exit 1\n")
	fail := 1
	second, err := newEvaluationRecord(m, secondCheck, "sha256:image-one", false, trace.Check{Ran: true, ExitCode: &fail}, nil, trace.VerdictFail, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := saveEvaluationRecord(out, second, secondCheck); err != nil {
		t.Fatal(err)
	}
	app, err := newWebApp(tasks, t.TempDir(), out)
	if err != nil {
		t.Fatal(err)
	}
	if response := webRequest(app, "GET", "/api/runs/run-one/evaluations", ""); response.Code != 200 {
		t.Fatalf("evaluation API: %d %s", response.Code, response.Body.String())
	}
	records, err := listEvaluationRecords(out, m.RunID)
	if err != nil || len(records) != 2 {
		t.Fatalf("records: %+v, %v", records, err)
	}
	if first.TaskVersion != second.TaskVersion || first.TaskSetVersion != second.TaskSetVersion || first.SnapshotSHA256 != second.SnapshotSHA256 || first.EvaluatorVersion == second.EvaluatorVersion || records[0].Verdict != trace.VerdictPass || records[1].Verdict != trace.VerdictFail || !records[0].Original || records[1].Original {
		t.Fatalf("independent findings: %+v", records)
	}
	// Changing only the check creates a new evaluator, not a new task.
	if err := os.WriteFile(tk.Check, secondCheck, 0o600); err != nil {
		t.Fatal(err)
	}
	newTask, err := taskVersion(tk)
	if err != nil || newTask != m.TaskVersion {
		t.Fatalf("task version changed with checker: %s %v", newTask, err)
	}
	newSet, err := taskSetVersion(tasks)
	if err != nil || newSet != m.TaskSetVersion || evaluatorVersion(firstCheck, "sha256:image-two") == first.EvaluatorVersion {
		t.Fatal("task set or evaluator image version is not independent")
	}
	if err := os.WriteFile(filepath.Join(tk.Repo, "answer.py"), []byte("value = 3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	changedTask, err := taskVersion(tk)
	if err != nil || changedTask == m.TaskVersion {
		t.Fatalf("task version missed baseline change: %s %v", changedTask, err)
	}
	if err := os.WriteFile(filepath.Join(snapshot, "answer.py"), []byte("value = 4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	changedSnapshot, err := snapshotVersion(snapshot)
	if err != nil || changedSnapshot == m.SnapshotSHA256 {
		t.Fatalf("snapshot version missed change: %s %v", changedSnapshot, err)
	}
	if err := os.WriteFile(filepath.Join(out, m.RunID, "evaluations", second.ID+".check.sh"), firstCheck, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := listEvaluationRecords(out, m.RunID); err == nil {
		t.Fatal("accepted evaluation with modified checker bytes")
	}
}

func TestRecheckRejectsChangedEvidenceBeforeDocker(t *testing.T) {
	tasks := t.TempDir()
	makeTask(t, tasks, "001-example", "001-example")
	tk, err := findTask(tasks, "001")
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	runID := "run-one"
	snapshot := filepath.Join(out, runID, "snapshot")
	if err := os.MkdirAll(snapshot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(snapshot, "answer.py"), []byte("value = 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := newEvaluationManifest(tk, tasks, snapshot, runID)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeExclusiveJSON(filepath.Join(out, runID, "evaluation-manifest.json"), m); err != nil {
		t.Fatal(err)
	}
	// Recheck requires a final trace; a manifest alone cannot imply a verdict.
	tracesDir := t.TempDir()
	if _, err := recheckRun(t.Context(), runID, tasks, tracesDir, out, ""); err == nil {
		t.Fatal("accepted a run without a final trace")
	}
	now := time.Now().UTC()
	code := 0
	tr := &trace.Trace{SchemaVersion: trace.SchemaVersion, RunID: runID, TaskID: tk.ID, Pod: "fixture", StartedAt: now, EndedAt: now, ExitReason: trace.ReasonCheckPassed, Verdict: trace.VerdictPass, Check: trace.Check{Ran: true, ExitCode: &code}}
	if _, err := trace.Write(tracesDir, tr); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(snapshot, "answer.py"), []byte("tampered\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := recheckRun(t.Context(), runID, tasks, tracesDir, out, ""); err == nil {
		t.Fatal("accepted changed frozen output")
	}
}

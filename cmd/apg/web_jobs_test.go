package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tushar-patel28/agent-proving-ground/internal/eventstore"
	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

func TestWebRecoversLegacyInterruptedJobWithEvents(t *testing.T) {
	tracesDir := t.TempDir()
	outDir := t.TempDir()
	store := webJobStore{dir: filepath.Join(tracesDir, "jobs")}
	j := webJob{ID: "job-one", Task: "001-fix-function", State: jobRunning, StartedAt: time.Now().UTC(), RunID: "fixture-run"}
	if err := store.save(j); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(tracesDir, "fixture-run.events.jsonl"), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	event, err := eventstore.New("fixture-run", "controlled:claude-code:native", "run_started", map[string]string{"task": j.Task})
	if err != nil {
		t.Fatal(err)
	}
	if err := eventstore.Append(f, event); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	// A crash can leave a partial final trace; it must not become a verdict.
	if err := os.WriteFile(filepath.Join(tracesDir, "fixture-run.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := newWebApp(filepath.Join("..", "..", "tasks"), tracesDir, outDir)
	if err != nil {
		t.Fatal(err)
	}
	w := webRequest(a, "GET", "/api/jobs/job-one", "")
	var got webJob
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil {
		t.Fatalf("job response: %d %s", w.Code, w.Body.String())
	}
	if got.State != jobInterrupted || got.EndedAt == nil || !hasJobArtifact(got.Artifacts, "events") || hasJobArtifact(got.Artifacts, "trace") {
		t.Fatalf("recovered job: %+v", got)
	}
	if w := webRequest(a, "GET", "/api/runs/fixture-run/events", ""); w.Code != 200 || !containsEvent(w.Body.Bytes(), "run_started") {
		t.Fatalf("retained events: %d %s", w.Code, w.Body.String())
	}
	again, err := newWebApp(a.tasksDir, tracesDir, outDir)
	if err != nil || again.jobs[j.ID].State != jobInterrupted {
		t.Fatalf("second restart: %+v, %v", again, err)
	}
}

func TestWebRecoversLegacyCompletedTraceAfterCrash(t *testing.T) {
	tracesDir := t.TempDir()
	store := webJobStore{dir: filepath.Join(tracesDir, "jobs")}
	j := webJob{ID: "job-one", Task: "001-fix-function", State: jobRunning, StartedAt: time.Now().UTC(), RunID: "fixture-run"}
	if err := store.save(j); err != nil {
		t.Fatal(err)
	}
	code := 0
	now := time.Now().UTC()
	tr := &trace.Trace{SchemaVersion: trace.SchemaVersion, RunID: j.RunID, TaskID: j.Task, Pod: "fixture", StartedAt: now, EndedAt: now, ExitReason: trace.ReasonCheckPassed, Verdict: trace.VerdictPass, Check: trace.Check{Ran: true, ExitCode: &code}}
	if _, err := trace.Write(tracesDir, tr); err != nil {
		t.Fatal(err)
	}
	a, err := newWebApp(filepath.Join("..", "..", "tasks"), tracesDir, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got := a.jobs[j.ID]
	if got.State != jobComplete || !hasJobArtifact(got.Artifacts, "trace") {
		t.Fatalf("recovered final trace: %+v", got)
	}
}

func TestWebCannotStartJobWithoutDurableRecord(t *testing.T) {
	tracesDir := t.TempDir()
	a, err := newWebApp(filepath.Join("..", "..", "tasks"), tracesDir, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tracesDir, "jobs"), []byte("blocked"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := webRequest(a, "POST", "/api/jobs", `{"task":"001-fix-function"}`)
	if w.Code != 500 || len(a.jobs) != 0 {
		t.Fatalf("start without persistence: %d %s", w.Code, w.Body.String())
	}
}

func TestWebJobDirectoryHasOneServer(t *testing.T) {
	store := webJobStore{dir: filepath.Join(t.TempDir(), "jobs")}
	first, err := store.lock()
	if err != nil {
		t.Fatal(err)
	}
	if second, err := store.lock(); err == nil {
		second.Close()
		t.Fatal("second server acquired the same job directory")
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	third, err := store.lock()
	if err != nil {
		t.Fatal(err)
	}
	third.Close()
}

func containsEvent(b []byte, kind string) bool {
	var e eventstore.Event
	return json.Unmarshal(b, &e) == nil && e.Type == kind
}

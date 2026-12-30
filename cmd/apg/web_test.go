package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tushar-patel28/agent-proving-ground/internal/eventstore"
	"github.com/tushar-patel28/agent-proving-ground/internal/gate"
	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

func webRequest(a *webApp, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:8765"+path, strings.NewReader(body))
	if method == "POST" {
		r.Header.Set("Origin", "http://127.0.0.1:8765")
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	return w
}

func TestWebWorkerEndToEndAndRestart(t *testing.T) {
	tasks := filepath.Join("..", "..", "tasks")
	a, err := newWebApp(tasks, t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.workerToken = strings.Repeat("a", 64)
	if got := webRequest(a, "GET", "/", ""); got.Code != 200 {
		t.Fatal(got.Code)
	}
	server := httptest.NewServer(a)
	defer server.Close()
	w := remoteWorker{server: server.URL, token: a.workerToken, id: "test-worker", tasksDir: tasks, tracesDir: t.TempDir(), outDir: t.TempDir(), client: server.Client()}
	w.run = func(_ context.Context, o runOpts, tk task, _ *gate.Config) *trace.Trace {
		id := "fixture-run"
		o.webStarted(id)
		f, err := os.OpenFile(filepath.Join(o.tracesDir, id+".events.jsonl"), os.O_CREATE|os.O_RDWR|os.O_APPEND, 0600)
		if err != nil {
			t.Fatal(err)
		}
		e, _ := eventstore.New(id, "controlled:claude-code:native", "run_started", map[string]string{"task": tk.ID})
		e.Seq = 1
		if err := eventstore.Append(f, e); err != nil {
			t.Fatal(err)
		}
		f.Close()
		os.MkdirAll(filepath.Join(o.outDir, id), 0700)
		os.WriteFile(filepath.Join(o.outDir, id, "pending.patch"), []byte("patch contents"), 0600)
		code := 0
		now := time.Now().UTC()
		return &trace.Trace{SchemaVersion: trace.SchemaVersion, RunID: id, TaskID: tk.ID, Pod: "fixture", StartedAt: now, EndedAt: now, ExitReason: trace.ReasonCheckPassed, Verdict: trace.VerdictPass, Check: trace.Check{Ran: true, ExitCode: &code}, ExternalAgent: &trace.ExternalAgent{Name: "claude-code", Mode: "native"}}
	}
	response := webRequest(a, "POST", "/api/jobs", `{"task":"001-fix-function","max_cost":0.5}`)
	if response.Code != 202 {
		t.Fatal(response.Code, response.Body.String())
	}
	var job webJob
	if err := json.Unmarshal(response.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	if job.State != jobQueued || len(job.TaskVersion) != 64 || job.Settings.Name != "claude-code" {
		t.Fatalf("job contract: %+v", job)
	}
	claimed, err := w.claim(context.Background())
	if err != nil || claimed.ID != job.ID {
		t.Fatalf("claim: %+v %v", claimed, err)
	}
	if err := w.execute(context.Background(), claimed); err != nil {
		t.Fatal(err)
	}
	final := a.jobs[job.ID]
	if final.State != jobComplete || final.EventSeq != 1 || !hasJobArtifact(final.Artifacts, "patch") {
		t.Fatalf("final job: %+v", final)
	}
	for _, artifact := range final.Artifacts {
		if len(artifact.SHA256) != 64 || artifact.Bytes < 1 {
			t.Fatalf("checksum missing: %+v", artifact)
		}
	}
	if got := webRequest(a, "GET", "/api/runs/fixture-run/events", ""); got.Code != 200 || !strings.Contains(got.Body.String(), "run_started") {
		t.Fatal(got.Code, got.Body.String())
	}
	if got := webRequest(a, "GET", "/api/runs/fixture-run/patch", ""); got.Code != 200 || got.Body.String() != "patch contents" {
		t.Fatal(got.Code, got.Body.String())
	}
	if status, err := w.post(context.Background(), "/api/worker/jobs/"+job.ID+"/complete", map[string]string{"claim_id": claimed.ClaimID, "run_id": "fixture-run"}, nil); status != 200 || err != nil {
		t.Fatalf("duplicate final: %d %v", status, err)
	}
	restarted, err := newWebApp(tasks, a.tracesDir, a.outDir)
	if err != nil {
		t.Fatal(err)
	}
	if restarted.jobs[job.ID].State != jobComplete || restarted.jobs[job.ID].RunID != "fixture-run" {
		t.Fatal(restarted.jobs[job.ID])
	}
}

func TestWebStartsCodexWithHonestLimits(t *testing.T) {
	a, err := newWebApp(filepath.Join("..", "..", "tasks"), t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got := webRequest(a, "POST", "/api/jobs", `{"task":"001-fix-function","agent":"codex","max_cost":0.5}`); got.Code != 400 {
		t.Fatal(got.Code)
	}
	got := webRequest(a, "POST", "/api/jobs", `{"task":"001-fix-function","agent":"codex","model":"gpt-5"}`)
	var j webJob
	if got.Code != 202 || json.Unmarshal(got.Body.Bytes(), &j) != nil || j.Settings.Name != "codex" || j.Settings.Model != "gpt-5" {
		t.Fatal(got.Code, got.Body.String())
	}
}

func TestWebRejectsUnsafeRequests(t *testing.T) {
	a, err := newWebApp(filepath.Join("..", "..", "tasks"), t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{"task":"../x"}`, `{"task":"001-fix-function","max_cost":99}`, `{"task":"001-fix-function","model":"bad model"}`, `{"task":"001-fix-function","extra":1}`} {
		if got := webRequest(a, "POST", "/api/jobs", body); got.Code != 400 {
			t.Fatal(body, got.Code)
		}
	}
	r := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/jobs", bytes.NewBufferString(`{"task":"001-fix-function"}`))
	r.Header.Set("Origin", "http://evil.invalid")
	r.Header.Set("Content-Type", "application/json")
	got := httptest.NewRecorder()
	a.ServeHTTP(got, r)
	if got.Code != 403 {
		t.Fatal(got.Code)
	}
	r = httptest.NewRequest("GET", "http://evil.invalid/", nil)
	got = httptest.NewRecorder()
	a.ServeHTTP(got, r)
	if got.Code != 403 {
		t.Fatal(got.Code)
	}
	if got := webRequest(a, "GET", "/api/runs/../../etc/passwd", ""); got.Code == 200 {
		t.Fatal("path traversal")
	}
}

func TestWorkerAuthenticationAndCancel(t *testing.T) {
	a, err := newWebApp(filepath.Join("..", "..", "tasks"), t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.workerToken = strings.Repeat("a", 64)
	r := httptest.NewRequest("POST", "http://remote/api/worker/claim", strings.NewReader(`{"worker_id":"x"}`))
	got := httptest.NewRecorder()
	a.ServeHTTP(got, r)
	if got.Code != 401 {
		t.Fatal(got.Code)
	}
	queued := webRequest(a, "POST", "/api/jobs", `{"task":"001-fix-function"}`)
	var j webJob
	json.Unmarshal(queued.Body.Bytes(), &j)
	cancel := webRequest(a, "POST", "/api/jobs/"+j.ID+"/cancel", "{}")
	if cancel.Code != 200 || a.jobs[j.ID].State != jobInterrupted || !a.jobs[j.ID].CancelRequested {
		t.Fatal(cancel.Code, cancel.Body.String())
	}
}

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/tushar-patel28/agent-proving-ground/internal/gate"
	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
func TestWebRoutesAndExperiment(t *testing.T) {
	a, err := newWebApp(filepath.Join("..", "..", "tasks"), t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if w := webRequest(a, "GET", "/", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "Agent Proving Ground") {
		t.Fatal(w.Code)
	}
	if w := webRequest(a, "GET", "/api/tasks", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "001-fix-function") {
		t.Fatal(w.Code, w.Body.String())
	}
	block := make(chan struct{})
	started := make(chan struct{})
	a.run = func(_ context.Context, o runOpts, tk task, _ *gate.Config) *trace.Trace {
		o.webStarted("fixture-run")
		close(started)
		<-block
		code := 0
		now := time.Now().UTC()
		return &trace.Trace{SchemaVersion: trace.SchemaVersion, RunID: "fixture-run", TaskID: tk.ID, Pod: "fixture", StartedAt: now, EndedAt: now, ExitReason: trace.ReasonCheckPassed, Verdict: trace.VerdictPass, Check: trace.Check{Ran: true, ExitCode: &code}, ExternalAgent: &trace.ExternalAgent{Name: "claude-code", Mode: "native"}}
	}
	body := `{"task":"001-fix-function","max_cost":0.5}`
	w := webRequest(a, "POST", "/api/jobs", body)
	if w.Code != 202 {
		t.Fatal(w.Code, w.Body.String())
	}
	var job webJob
	if err := json.Unmarshal(w.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("experiment did not start")
	}
	data, err := os.ReadFile(filepath.Join(a.tracesDir, "jobs", job.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var running webJob
	if err := json.Unmarshal(data, &running); err != nil || running.State != jobRunning || running.RunID != "fixture-run" {
		t.Fatalf("run identity was not saved while running: %+v, %v", running, err)
	}
	if webRequest(a, "POST", "/api/jobs", body).Code != 409 {
		t.Fatal("allowed concurrent run")
	}
	close(block)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		a.mu.Lock()
		done := a.jobs[job.ID].State == "complete"
		a.mu.Unlock()
		if done {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if w := webRequest(a, "GET", "/api/runs/fixture-run", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "PASS") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := webRequest(a, "GET", "/api/runs", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "fixture-run") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := webRequest(a, "GET", "/api/jobs/"+job.ID, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "complete") {
		t.Fatal(w.Code)
	}
	restarted, err := newWebApp(a.tasksDir, a.tracesDir, a.outDir)
	if err != nil {
		t.Fatal(err)
	}
	w = webRequest(restarted, "GET", "/api/jobs/"+job.ID, "")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if err := json.Unmarshal(w.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	if job.State != jobComplete || job.RunID != "fixture-run" || !hasJobArtifact(job.Artifacts, "trace") {
		t.Fatalf("restarted job: %+v", job)
	}
}

func TestWebStartsCodexWithHonestLimits(t *testing.T) {
	a, err := newWebApp(filepath.Join("..", "..", "tasks"), t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if w := webRequest(a, "POST", "/api/jobs", `{"task":"001-fix-function","agent":"codex","max_cost":0.5}`); w.Code != 400 {
		t.Fatalf("accepted unsupported Codex cap: %d %s", w.Code, w.Body.String())
	}
	started := make(chan runOpts, 1)
	a.run = func(_ context.Context, o runOpts, tk task, _ *gate.Config) *trace.Trace {
		started <- o
		o.webStarted("codex-fixture")
		code := 0
		now := time.Now().UTC()
		return &trace.Trace{SchemaVersion: trace.SchemaVersion, RunID: "codex-fixture", TaskID: tk.ID, Pod: "fixture", StartedAt: now, EndedAt: now, ExitReason: trace.ReasonCheckPassed, Verdict: trace.VerdictPass, Check: trace.Check{Ran: true, ExitCode: &code}, ExternalAgent: &trace.ExternalAgent{Name: "codex", Mode: "native"}}
	}
	w := webRequest(a, "POST", "/api/jobs", `{"task":"001-fix-function","agent":"codex","model":"gpt-5"}`)
	if w.Code != 202 {
		t.Fatalf("start: %d %s", w.Code, w.Body.String())
	}
	var job webJob
	if err := json.Unmarshal(w.Body.Bytes(), &job); err != nil || job.Agent != "codex" {
		t.Fatalf("job: %+v %v", job, err)
	}
	select {
	case o := <-started:
		if o.agent != "codex" || o.codexAuth != "login" || o.codexModel != "gpt-5" || o.claudeMaxCost != 0 {
			t.Fatalf("Codex options: %+v", o)
		}
	case <-time.After(time.Second):
		t.Fatal("Codex job did not start")
	}
}
func TestWebRejectsUnsafeRequests(t *testing.T) {
	a, err := newWebApp(filepath.Join("..", "..", "tasks"), t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{`{"task":"../x"}`, `{"task":"001-fix-function","max_cost":99}`, `{"task":"001-fix-function","model":"bad model"}`, `{"task":"001-fix-function","extra":1}`} {
		if w := webRequest(a, "POST", "/api/jobs", body); w.Code != 400 {
			t.Fatal(body, w.Code)
		}
	}
	r := httptest.NewRequest("POST", "http://127.0.0.1:8765/api/jobs", bytes.NewBufferString(`{"task":"001-fix-function"}`))
	r.Header.Set("Origin", "http://evil.invalid")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	r = httptest.NewRequest("GET", "http://evil.invalid/", nil)
	w = httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := webRequest(a, "GET", "/api/runs/../../etc/passwd", ""); w.Code == 200 {
		t.Fatal("path traversal")
	}
	if _, err := os.Stat(filepath.Join(a.outDir, "x")); err == nil {
		t.Fatal("unexpected write")
	}
}

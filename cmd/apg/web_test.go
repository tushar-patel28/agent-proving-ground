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
	a := newWebApp(filepath.Join("..", "..", "tasks"), t.TempDir(), t.TempDir())
	if w := webRequest(a, "GET", "/", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "Agent Proving Ground") {
		t.Fatal(w.Code)
	}
	if w := webRequest(a, "GET", "/api/tasks", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "001-fix-function") {
		t.Fatal(w.Code, w.Body.String())
	}
	block := make(chan struct{})
	a.run = func(_ context.Context, o runOpts, tk task, _ *gate.Config) *trace.Trace {
		o.webStarted("fixture-run")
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
}
func TestWebRejectsUnsafeRequests(t *testing.T) {
	a := newWebApp(filepath.Join("..", "..", "tasks"), t.TempDir(), t.TempDir())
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

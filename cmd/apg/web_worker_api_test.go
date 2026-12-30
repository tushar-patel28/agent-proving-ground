package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tushar-patel28/agent-proving-ground/internal/eventstore"
	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

func TestWorkerLeaseRestartAndSingleResult(t *testing.T) {
	tasks := filepath.Join("..", "..", "tasks")
	traces := t.TempDir()
	a, err := newWebApp(tasks, traces, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.workerToken = strings.Repeat("b", 64)
	queued := webRequest(a, "POST", "/api/jobs", `{"task":"001-fix-function"}`)
	var j webJob
	if err := json.Unmarshal(queued.Body.Bytes(), &j); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(a)
	defer server.Close()
	worker := remoteWorker{server: server.URL, token: a.workerToken, id: "worker-one", client: server.Client()}
	first, err := worker.claim(context.Background())
	if err != nil || first.ID != j.ID {
		t.Fatalf("first claim: %+v %v", first, err)
	}
	if _, err := worker.heartbeat(context.Background(), first, "first-attempt"); err != nil {
		t.Fatal(err)
	}
	restarted, err := newWebApp(tasks, traces, a.outDir)
	if err != nil {
		t.Fatal(err)
	}
	restarted.workerToken = a.workerToken
	if restarted.jobs[j.ID].State != jobRunning || restarted.jobs[j.ID].ClaimID != first.ClaimID {
		t.Fatal("restart dropped claim")
	}
	if second, err := worker.claim(context.Background()); err != nil || second != nil {
		t.Fatalf("job double claimed: %+v %v", second, err)
	}
	past := time.Now().Add(-time.Second)
	a.jobs[j.ID].LeaseUntil = &past
	second, err := worker.claim(context.Background())
	if err != nil || second == nil || second.ClaimID == first.ClaimID {
		t.Fatalf("reclaim: %+v %v", second, err)
	}
	if len(second.Attempts) != 1 || second.Attempts[0].RunID != "first-attempt" {
		t.Fatalf("earlier attempt lost: %+v", second.Attempts)
	}
	if status, err := worker.post(context.Background(), "/api/worker/jobs/"+j.ID+"/heartbeat", map[string]string{"claim_id": first.ClaimID}, nil); status != 409 || err == nil {
		t.Fatalf("old claim accepted: %d %v", status, err)
	}
	if status, err := worker.post(context.Background(), "/api/worker/jobs/"+j.ID+"/fail", map[string]string{"claim_id": second.ClaimID, "error": "worker setup failed"}, nil); status != 200 || err != nil {
		t.Fatalf("fail job: %d %v", status, err)
	}
	if a.jobs[j.ID].State != jobError || a.jobs[j.ID].Error != "worker setup failed" {
		t.Fatal(a.jobs[j.ID])
	}
	if status, err := worker.post(context.Background(), "/api/worker/jobs/"+j.ID+"/fail", map[string]string{"claim_id": second.ClaimID, "error": "second result"}, nil); status != 409 || err == nil {
		t.Fatalf("second result accepted: %d %v", status, err)
	}
}

func TestWorkerClaimsOnlyConfiguredAgents(t *testing.T) {
	a, err := newWebApp(filepath.Join("..", "..", "tasks"), t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.workerToken = strings.Repeat("e", 64)
	server := httptest.NewServer(a)
	defer server.Close()
	for _, body := range []string{`{"task":"001-fix-function"}`, `{"task":"001-fix-function","agent":"codex"}`} {
		if response := webRequest(a, "POST", "/api/jobs", body); response.Code != 202 {
			t.Fatal(response.Code, response.Body.String())
		}
	}
	worker := remoteWorker{server: server.URL, token: a.workerToken, id: "codex-only", agents: []string{"codex"}, client: server.Client()}
	claim, err := worker.claim(context.Background())
	if err != nil || claim == nil || claim.Agent != "codex" {
		t.Fatalf("codex-only claim: %+v %v", claim, err)
	}
	if next, err := worker.claim(context.Background()); err != nil || next != nil {
		t.Fatalf("codex worker claimed Claude job: %+v %v", next, err)
	}
	if status, err := worker.post(context.Background(), "/api/worker/claim", map[string]any{"worker_id": "bad", "agents": []string{"unknown"}}, nil); status != 400 || err == nil {
		t.Fatalf("invalid capability accepted: %d %v", status, err)
	}
	worker.agents = []string{"claude-code"}
	claim, err = worker.claim(context.Background())
	if err != nil || claim == nil || claim.Agent != "claude-code" {
		t.Fatalf("Claude-only claim: %+v %v", claim, err)
	}
}

func TestRunningCancellationReachesWorker(t *testing.T) {
	a, err := newWebApp(filepath.Join("..", "..", "tasks"), t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.workerToken = strings.Repeat("c", 64)
	server := httptest.NewServer(a)
	defer server.Close()
	worker := remoteWorker{server: server.URL, token: a.workerToken, id: "worker-one", client: server.Client()}
	queued := webRequest(a, "POST", "/api/jobs", `{"task":"001-fix-function"}`)
	var job webJob
	if err := json.Unmarshal(queued.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	claim, err := worker.claim(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	response := webRequest(a, "POST", "/api/jobs/"+job.ID+"/cancel", "{}")
	if response.Code != 200 || a.jobs[job.ID].State != jobRunning {
		t.Fatal(response.Code, response.Body.String())
	}
	stop, err := worker.heartbeat(context.Background(), claim, "")
	if err != nil || !stop {
		t.Fatalf("cancel not delivered: %v %v", stop, err)
	}
}

func TestWorkerCrashRecoveryKeepsReceivedEvents(t *testing.T) {
	tasks := filepath.Join("..", "..", "tasks")
	traces := t.TempDir()
	out := t.TempDir()
	a, err := newWebApp(tasks, traces, out)
	if err != nil {
		t.Fatal(err)
	}
	a.workerToken = strings.Repeat("d", 64)
	queued := webRequest(a, "POST", "/api/jobs", `{"task":"001-fix-function"}`)
	var job webJob
	if err := json.Unmarshal(queued.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(a)
	worker := remoteWorker{server: server.URL, token: a.workerToken, id: "crashed-worker", client: server.Client()}
	first, err := worker.claim(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if first.Attempt != 1 || first.MaxAttempts != defaultJobAttempts || first.AttemptDeadline == nil {
		t.Fatalf("incomplete claim: %+v", first)
	}
	if _, err := worker.heartbeat(context.Background(), first, "crash-run"); err != nil {
		t.Fatal(err)
	}
	e, err := eventstore.New("crash-run", "controlled:test", "run_started", map[string]string{"task": job.Task})
	if err != nil {
		t.Fatal(err)
	}
	e.Seq = 1
	payload := map[string]any{"claim_id": first.ClaimID, "run_id": "crash-run", "events": []eventstore.Event{e}}
	if status, err := worker.post(context.Background(), "/api/worker/jobs/"+job.ID+"/events", payload, nil); status != 200 || err != nil {
		t.Fatalf("event upload: %d %v", status, err)
	}
	if status, err := worker.post(context.Background(), "/api/worker/jobs/"+job.ID+"/events", payload, nil); status != 200 || err != nil {
		t.Fatalf("event replay: %d %v", status, err)
	}
	changed := e
	changed.Type = "different_event"
	if status, err := worker.post(context.Background(), "/api/worker/jobs/"+job.ID+"/events", map[string]any{"claim_id": first.ClaimID, "run_id": "crash-run", "events": []eventstore.Event{changed}}, nil); status != 409 || err == nil {
		t.Fatalf("changed replay accepted: %d %v", status, err)
	}
	events, err := eventstore.Read(filepath.Join(traces, "crash-run.events.jsonl"))
	if err != nil || len(events) != 1 {
		t.Fatalf("replay doubled event: %d %v", len(events), err)
	}
	code := 0
	recordedAt := time.Now().UTC()
	partialTrace := &trace.Trace{SchemaVersion: trace.SchemaVersion, RunID: "crash-run", TaskID: job.Task, Pod: "fixture", StartedAt: recordedAt, EndedAt: recordedAt, ExitReason: trace.ReasonCheckPassed, Verdict: trace.VerdictPass, Check: trace.Check{Ran: true, ExitCode: &code}}
	traceBytes, err := json.Marshal(partialTrace)
	if err != nil {
		t.Fatal(err)
	}
	if err := worker.upload(context.Background(), first, "crash-run", "trace", "", traceBytes); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Second)
	a.jobs[job.ID].LeaseUntil = &past
	if err := a.jobStore.save(*a.jobs[job.ID]); err != nil {
		t.Fatal(err)
	}
	server.Close() // no worker heartbeat or completion
	restarted, err := newWebApp(tasks, traces, out)
	if err != nil {
		t.Fatal(err)
	}
	restarted.workerToken = a.workerToken
	recovered := restarted.jobs[job.ID]
	if recovered.State != jobQueued || recovered.Attempt != 1 || recovered.RunID != "" || len(recovered.Attempts) != 1 || recovered.Attempts[0].EventSeq != 1 || !hasJobArtifact(recovered.Attempts[0].Artifacts, "events") {
		t.Fatalf("lost crash evidence: %+v", recovered)
	}
	if got := webRequest(restarted, "GET", "/api/runs/crash-run/events", ""); got.Code != 200 || !strings.Contains(got.Body.String(), e.ID) {
		t.Fatalf("event journal unavailable: %d %s", got.Code, got.Body.String())
	}
	if got := webRequest(restarted, "GET", "/api/runs", ""); got.Code != 200 || strings.Contains(got.Body.String(), "crash-run") {
		t.Fatalf("uncommitted trace listed as a result: %d %s", got.Code, got.Body.String())
	}
	secondServer := httptest.NewServer(restarted)
	defer secondServer.Close()
	next := remoteWorker{server: secondServer.URL, token: a.workerToken, id: "replacement-worker", client: secondServer.Client()}
	second, err := next.claim(context.Background())
	if err != nil || second.Attempt != 2 || second.ClaimID == first.ClaimID {
		t.Fatalf("retry claim: %+v %v", second, err)
	}
	if status, err := next.post(context.Background(), "/api/worker/jobs/"+job.ID+"/heartbeat", map[string]string{"claim_id": first.ClaimID}, nil); status != 409 || err == nil {
		t.Fatalf("old claim accepted: %d %v", status, err)
	}
	// A hard attempt deadline fences even a worker that continues heartbeating.
	restarted.jobs[job.ID].AttemptDeadline = &past
	if status, err := next.post(context.Background(), "/api/worker/jobs/"+job.ID+"/heartbeat", map[string]string{"claim_id": second.ClaimID}, nil); status != 409 || err == nil {
		t.Fatalf("expired deadline accepted: %d %v", status, err)
	}
	if err := restarted.recoverJobs(time.Now()); err != nil {
		t.Fatal(err)
	}
	third, err := next.claim(context.Background())
	if err != nil || third.Attempt != 3 {
		t.Fatalf("third claim: %+v %v", third, err)
	}
	restarted.jobs[job.ID].LeaseUntil = &past
	if err := restarted.recoverJobs(time.Now()); err != nil {
		t.Fatal(err)
	}
	final := restarted.jobs[job.ID]
	if final.State != jobError || final.EndedAt == nil || final.Attempt != 3 || !strings.Contains(final.Error, "exhausted") {
		t.Fatalf("retry cap: %+v", final)
	}
	if j, err := next.claim(context.Background()); err != nil || j != nil {
		t.Fatalf("exhausted job claimed: %+v %v", j, err)
	}
	if _, err := os.Stat(filepath.Join(traces, "crash-run.events.jsonl")); err != nil {
		t.Fatal(err)
	}
}

func TestCompletionReplayAfterLostResponse(t *testing.T) {
	a, err := newWebApp(filepath.Join("..", "..", "tasks"), t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.workerToken = strings.Repeat("e", 64)
	var lost atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/complete") && lost.CompareAndSwap(false, true) {
			captured := httptest.NewRecorder()
			a.ServeHTTP(captured, r)
			if captured.Code != 200 {
				t.Errorf("first completion: %d %s", captured.Code, captured.Body.String())
			}
			http.Error(w, "response lost", 503)
			return
		}
		a.ServeHTTP(w, r)
	}))
	defer server.Close()
	worker := remoteWorker{server: server.URL, token: a.workerToken, id: "worker", client: server.Client(), tracesDir: t.TempDir(), outDir: t.TempDir()}
	queued := webRequest(a, "POST", "/api/jobs", `{"task":"001-fix-function"}`)
	var job webJob
	if err := json.Unmarshal(queued.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	claim, err := worker.claim(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	code := 0
	tr := &trace.Trace{SchemaVersion: trace.SchemaVersion, RunID: "replay-run", TaskID: job.Task, Pod: "fixture", StartedAt: now, EndedAt: now, ExitReason: trace.ReasonCheckPassed, Verdict: trace.VerdictPass, Check: trace.Check{Ran: true, ExitCode: &code}}
	if err := worker.finish(context.Background(), claim, tr.RunID, new(int), tr); err != nil {
		t.Fatal(err)
	}
	if !lost.Load() || a.jobs[job.ID].State != jobComplete || a.jobs[job.ID].RunID != tr.RunID {
		t.Fatalf("completion replay failed: %+v", a.jobs[job.ID])
	}
}

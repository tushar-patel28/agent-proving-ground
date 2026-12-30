package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

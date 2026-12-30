package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/tushar-patel28/agent-proving-ground/internal/eventstore"
	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

const workerLease = 30 * time.Second

func loadWorkerToken(path string) (string, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", err
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		random := make([]byte, 32)
		if _, err = rand.Read(random); err != nil {
			return "", err
		}
		token := hex.EncodeToString(random)
		if err = os.WriteFile(path, []byte(token+"\n"), 0600); err != nil {
			return "", err
		}
		return token, nil
	}
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.Mode().Perm()&0077 != 0 {
		return "", fmt.Errorf("worker token file %s must be private (mode 0600)", path)
	}
	token := strings.TrimSpace(string(b))
	if len(token) < 32 {
		return "", errors.New("worker token is too short")
	}
	return token, nil
}

func workerJSON(w http.ResponseWriter, r *http.Request, out any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		webError(w, 400, "invalid worker request")
		return false
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		webError(w, 400, "extra worker request data")
		return false
	}
	return true
}

func (a *webApp) workerRoute(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if a.workerToken == "" || subtle.ConstantTimeCompare([]byte(token), []byte(a.workerToken)) != 1 {
		webError(w, 401, "worker authentication required")
		return
	}
	if r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	if r.URL.Path == "/api/worker/claim" {
		a.claimJob(w, r)
		return
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/worker/jobs/"), "/")
	if len(parts) < 2 || !runIDArg.MatchString(parts[0]) {
		http.NotFound(w, r)
		return
	}
	switch {
	case len(parts) == 2 && parts[1] == "heartbeat":
		a.heartbeatJob(w, r, parts[0])
	case len(parts) == 2 && parts[1] == "events":
		a.eventsJob(w, r, parts[0])
	case len(parts) == 2 && parts[1] == "complete":
		a.completeJob(w, r, parts[0])
	case len(parts) == 2 && parts[1] == "fail":
		a.failJob(w, r, parts[0])
	case len(parts) == 3 && parts[1] == "artifact":
		a.artifactJob(w, r, parts[0], parts[2])
	default:
		http.NotFound(w, r)
	}
}

func (a *webApp) claimJob(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkerID string   `json:"worker_id"`
		Agents   []string `json:"agents"`
	}
	if !workerJSON(w, r, &req) {
		return
	}
	if len(req.WorkerID) < 1 || len(req.WorkerID) > 100 {
		webError(w, 400, "invalid worker ID")
		return
	}
	// Older workers send no agent list and retain their original behavior.
	if len(req.Agents) > 0 {
		seen := map[string]bool{}
		for _, agent := range req.Agents {
			if (agent != "claude-code" && agent != "codex") || seen[agent] {
				webError(w, 400, "invalid worker agents")
				return
			}
			seen[agent] = true
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.recoverJobsLocked(time.Now().UTC()); err != nil {
		webError(w, 500, "cannot recover jobs")
		return
	}
	list := make([]*webJob, 0, len(a.jobs))
	for _, j := range a.jobs {
		list = append(list, j)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].StartedAt.Before(list[j].StartedAt) })
	now := time.Now().UTC()
	for _, j := range list {
		if j.State != jobQueued {
			continue
		}
		if len(req.Agents) > 0 && !slices.Contains(req.Agents, j.Agent) {
			continue
		}
		if j.CancelRequested {
			old := *j
			interruptWebJob(j)
			if err := a.jobStore.save(*j); err != nil {
				*j = old
				webError(w, 500, "cannot cancel job")
				return
			}
			continue
		}
		b := make([]byte, 16)
		if _, err := rand.Read(b); err != nil {
			webError(w, 500, "cannot claim job")
			return
		}
		old := *j
		if j.MaxAttempts == 0 {
			j.MaxAttempts = defaultJobAttempts
		}
		if j.Attempt >= j.MaxAttempts {
			webError(w, 500, "invalid queued attempt count")
			return
		}
		j.State = jobRunning
		j.Attempt++
		j.ClaimID = hex.EncodeToString(b)
		j.WorkerID = req.WorkerID
		until := now.Add(workerLease)
		j.LeaseUntil = &until
		limit := time.Duration(j.AttemptTimeoutSeconds) * time.Second
		if limit <= 0 {
			limit = 20 * time.Minute
		} // jobs queued before time limits were added
		deadline := now.Add(limit)
		j.AttemptDeadline = &deadline
		// A new attempt has its own event journal and run ID. Previous evidence
		// remains on disk under the previous run ID.
		j.RunID = ""
		j.EventSeq = 0
		j.Artifacts = nil
		j.Error = ""
		if err := a.jobStore.save(*j); err != nil {
			*j = old
			webError(w, 500, "cannot save claim")
			return
		}
		sendJSON(w, 200, j)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *webApp) claimed(w http.ResponseWriter, id, claim string) (*webJob, bool) {
	j := a.jobs[id]
	if j == nil {
		webError(w, 404, "job not found")
		return nil, false
	}
	if j.State == jobComplete || j.State == jobError || j.State == jobInterrupted {
		webError(w, 409, "job already finalized")
		return nil, false
	}
	if j.State != jobRunning || claim == "" || j.ClaimID != claim {
		webError(w, 409, "claim no longer owns job")
		return nil, false
	}
	now := time.Now().UTC()
	if j.LeaseUntil == nil || !j.LeaseUntil.After(now) || (j.AttemptDeadline != nil && !j.AttemptDeadline.After(now)) {
		webError(w, 409, "claim expired")
		return nil, false
	}
	return j, true
}

func (a *webApp) heartbeatJob(w http.ResponseWriter, r *http.Request, id string) {
	var req struct {
		ClaimID string `json:"claim_id"`
		RunID   string `json:"run_id,omitempty"`
	}
	if !workerJSON(w, r, &req) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	j, ok := a.claimed(w, id, req.ClaimID)
	if !ok {
		return
	}
	if req.RunID != "" && (!runIDArg.MatchString(req.RunID) || (j.RunID != "" && j.RunID != req.RunID)) {
		webError(w, 409, "run ID mismatch")
		return
	}
	old := *j
	if req.RunID != "" {
		j.RunID = req.RunID
	}
	until := time.Now().UTC().Add(workerLease)
	if j.AttemptDeadline != nil && until.After(*j.AttemptDeadline) {
		until = *j.AttemptDeadline
	}
	j.LeaseUntil = &until
	if err := a.jobStore.save(*j); err != nil {
		*j = old
		webError(w, 500, "cannot save heartbeat")
		return
	}
	sendJSON(w, 200, map[string]any{"cancel_requested": j.CancelRequested, "lease_until": until, "attempt_deadline": j.AttemptDeadline})
}

func (a *webApp) eventsJob(w http.ResponseWriter, r *http.Request, id string) {
	var req struct {
		ClaimID string             `json:"claim_id"`
		RunID   string             `json:"run_id"`
		Events  []eventstore.Event `json:"events"`
	}
	if !workerJSON(w, r, &req) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	j, ok := a.claimed(w, id, req.ClaimID)
	if !ok {
		return
	}
	if j.RunID == "" || j.RunID != req.RunID {
		webError(w, 409, "run ID mismatch")
		return
	}
	if len(req.Events) > 100 {
		webError(w, 400, "too many events")
		return
	}
	path := filepath.Join(a.tracesDir, j.RunID+".events.jsonl")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		webError(w, 500, "cannot open journal")
		return
	}
	defer f.Close()
	var recorded map[int]eventstore.Event
	for _, e := range req.Events {
		if e.SchemaVersion != eventstore.SchemaVersion || e.StreamID != j.RunID || e.Seq < 1 || e.Seq > j.EventSeq+1 {
			webError(w, 409, "event sequence mismatch")
			return
		}
		if e.Seq <= j.EventSeq {
			if recorded == nil {
				stored, err := eventstore.Read(path)
				if err != nil {
					webError(w, 500, "cannot verify event replay")
					return
				}
				recorded = make(map[int]eventstore.Event, len(stored))
				for _, prior := range stored {
					recorded[prior.Seq] = prior
				}
			}
			if prior, ok := recorded[e.Seq]; !ok || !reflect.DeepEqual(prior, e) {
				webError(w, 409, "event replay differs from stored event")
				return
			}
			continue
		}
		if err := eventstore.Append(f, e); err != nil {
			webError(w, 500, "cannot append event")
			return
		}
		j.EventSeq = e.Seq
		if err := a.jobStore.save(*j); err != nil {
			webError(w, 500, "cannot save event sequence")
			return
		}
	}
	j.Artifacts = mergeJobArtifacts(j.Artifacts, jobArtifacts(a.tracesDir, a.outDir, j.RunID))
	if err := a.jobStore.save(*j); err != nil {
		webError(w, 500, "cannot save event artifacts")
		return
	}
	sendJSON(w, 200, map[string]int{"event_seq": j.EventSeq})
}

func (a *webApp) artifactJob(w http.ResponseWriter, r *http.Request, id, kind string) {
	var dir string
	switch kind {
	case "trace":
		dir = a.tracesDir
	case "output":
		dir = a.outDir
	default:
		webError(w, 400, "unknown artifact")
		return
	}
	claim := r.Header.Get("X-APG-Claim")
	runID := r.Header.Get("X-APG-Run")
	declared := r.Header.Get("X-APG-SHA256")
	a.mu.Lock()
	defer a.mu.Unlock()
	j, ok := a.claimed(w, id, claim)
	if !ok {
		return
	}
	if j.RunID == "" || j.RunID != runID || len(declared) != 64 {
		webError(w, 409, "artifact identity mismatch")
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 128<<20))
	if err != nil {
		webError(w, 413, "artifact too large")
		return
	}
	sum := sha256.Sum256(b)
	if hex.EncodeToString(sum[:]) != declared {
		webError(w, 400, "artifact checksum mismatch")
		return
	}
	var path string
	switch kind {
	case "trace":
		path = filepath.Join(dir, runID+".json")
	case "output":
		rel := r.Header.Get("X-APG-Path")
		if !filepath.IsLocal(rel) || strings.Contains(rel, "\\") || strings.HasPrefix(rel, ".") {
			webError(w, 400, "invalid artifact path")
			return
		}
		path = filepath.Join(dir, runID, rel)
	}
	if kind == "trace" {
		tr, err := trace.Decode(strings.NewReader(string(b)))
		if err != nil || tr.RunID != runID || tr.TaskID != j.Task {
			webError(w, 400, "trace identity mismatch")
			return
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		webError(w, 500, "cannot store artifact")
		return
	}
	if old, err := os.ReadFile(path); err == nil {
		oldsum := sha256.Sum256(old)
		if oldsum != sum {
			webError(w, 409, "artifact already exists with other checksum")
			return
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		webError(w, 500, "cannot read artifact")
		return
	} else if err := writeAtomicBytes(path, b); err != nil {
		webError(w, 500, "cannot store artifact")
		return
	}
	if kind == "output" {
		j.Artifacts = mergeJobArtifacts(j.Artifacts, []webJobArtifact{{Kind: "output", Path: r.Header.Get("X-APG-Path"), SHA256: declared, Bytes: int64(len(b))}})
	}
	j.Artifacts = mergeJobArtifacts(j.Artifacts, jobArtifacts(a.tracesDir, a.outDir, runID))
	if err := a.jobStore.save(*j); err != nil {
		webError(w, 500, "cannot save artifact record")
		return
	}
	sendJSON(w, 200, map[string]string{"sha256": declared})
}

func writeAtomicBytes(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".apg-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err != nil {
		f.Close()
		return err
	}
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (a *webApp) completeJob(w http.ResponseWriter, r *http.Request, id string) {
	var req struct {
		ClaimID string `json:"claim_id"`
		RunID   string `json:"run_id"`
	}
	if !workerJSON(w, r, &req) {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if existing := a.jobs[id]; existing != nil && (existing.State == jobComplete || existing.State == jobError || existing.State == jobInterrupted) && existing.ClaimID == req.ClaimID && existing.RunID == req.RunID {
		sendJSON(w, 200, existing)
		return
	}
	j, ok := a.claimed(w, id, req.ClaimID)
	if !ok {
		return
	}
	if req.RunID == "" || req.RunID != j.RunID {
		webError(w, 409, "run ID mismatch")
		return
	}
	tr, err := readJobTrace(a.tracesDir, req.RunID)
	if err != nil || tr.RunID != req.RunID || tr.TaskID != j.Task {
		webError(w, 409, "final trace missing")
		return
	}
	old := *j
	finishWebJob(j, tr, nil, a.tracesDir, a.outDir)
	if err := a.jobStore.save(*j); err != nil {
		*j = old
		webError(w, 500, "cannot finalize job")
		return
	}
	sendJSON(w, 200, j)
}

func (a *webApp) failJob(w http.ResponseWriter, r *http.Request, id string) {
	var req struct {
		ClaimID string `json:"claim_id"`
		Error   string `json:"error"`
	}
	if !workerJSON(w, r, &req) {
		return
	}
	if len(req.Error) == 0 || len(req.Error) > 2048 {
		webError(w, 400, "invalid worker error")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	j, ok := a.claimed(w, id, req.ClaimID)
	if !ok {
		return
	}
	old := *j
	j.State = jobError
	j.Error = req.Error
	now := time.Now().UTC()
	j.EndedAt = &now
	if err := a.jobStore.save(*j); err != nil {
		*j = old
		webError(w, 500, "cannot save failed job")
		return
	}
	sendJSON(w, 200, j)
}

func (a *webApp) cancelJob(w http.ResponseWriter, id string) {
	if !runIDArg.MatchString(id) {
		webError(w, 400, "invalid job ID")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	j := a.jobs[id]
	if j == nil {
		webError(w, 404, "job not found")
		return
	}
	if j.State == jobComplete || j.State == jobError || j.State == jobInterrupted {
		sendJSON(w, 200, j)
		return
	}
	old := *j
	j.CancelRequested = true
	if j.State == jobQueued {
		interruptWebJob(j)
		j.Error = "Experiment cancelled before execution."
	}
	if err := a.jobStore.save(*j); err != nil {
		*j = old
		webError(w, 500, "cannot request cancellation")
		return
	}
	sendJSON(w, 200, j)
}

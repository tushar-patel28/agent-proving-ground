package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/tushar-patel28/agent-proving-ground/internal/eventstore"
	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

const (
	jobQueued          = "queued"
	jobRunning         = "running"
	jobComplete        = "complete"
	jobError           = "error"
	jobInterrupted     = "interrupted"
	defaultJobAttempts = 3
)

type webJobArtifact struct {
	Kind   string `json:"kind"`
	URL    string `json:"url"`
	Path   string `json:"path,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
	Bytes  int64  `json:"bytes,omitempty"`
}

type jobAgentSettings struct {
	Name       string  `json:"name"`
	Mode       string  `json:"mode"`
	Auth       string  `json:"auth"`
	Model      string  `json:"model,omitempty"`
	MaxCostUSD float64 `json:"max_cost_usd,omitempty"`
}

type jobAttempt struct {
	RunID     string           `json:"run_id"`
	EventSeq  int              `json:"event_seq"`
	Artifacts []webJobArtifact `json:"artifacts,omitempty"`
	Reason    string           `json:"reason,omitempty"`
	EndedAt   time.Time        `json:"ended_at,omitempty"`
}

type webJob struct {
	SchemaVersion         int              `json:"schema_version"`
	ID                    string           `json:"id"`
	Task                  string           `json:"task"`
	TaskVersion           string           `json:"task_version"`
	CheckSHA256           string           `json:"check_sha256,omitempty"`
	Settings              jobAgentSettings `json:"agent_settings"`
	Agent                 string           `json:"agent,omitempty"`
	State                 string           `json:"state"`
	StartedAt             time.Time        `json:"started_at"`
	EndedAt               *time.Time       `json:"ended_at,omitempty"`
	RunID                 string           `json:"run_id,omitempty"`
	Model                 string           `json:"model,omitempty"`
	MaxCostUSD            float64          `json:"max_cost_usd,omitempty"`
	Artifacts             []webJobArtifact `json:"artifacts,omitempty"`
	Attempts              []jobAttempt     `json:"previous_attempts,omitempty"`
	Error                 string           `json:"error,omitempty"`
	EventSeq              int              `json:"event_seq"`
	CancelRequested       bool             `json:"cancel_requested"`
	ClaimID               string           `json:"claim_id,omitempty"`
	WorkerID              string           `json:"worker_id,omitempty"`
	LeaseUntil            *time.Time       `json:"lease_until,omitempty"`
	AttemptDeadline       *time.Time       `json:"attempt_deadline,omitempty"`
	AttemptTimeoutSeconds int64            `json:"attempt_timeout_seconds"`
	Attempt               int              `json:"attempt"`
	MaxAttempts           int              `json:"max_attempts"`
	ResultCommitted       bool             `json:"result_committed"`
}

type webJobStore struct{ dir string }

// Only one local server may own a job directory. Otherwise a second server
// could mistake a live job for one interrupted by a restart.
func (s webJobStore) lock() (*os.File, error) {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(s.dir, ".server.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("another APG server is using %s: %w", s.dir, err)
	}
	return f, nil
}

func (s webJobStore) save(j webJob) error {
	if err := validateWebJob(j); err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, ".job-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if err := json.NewEncoder(f).Encode(j); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(s.dir, j.ID+".json")); err != nil {
		return err
	}
	d, err := os.Open(s.dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func validSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validateWebJob(j webJob) error {
	if !runIDArg.MatchString(j.ID) || !runIDArg.MatchString(j.Task) || (j.RunID != "" && !runIDArg.MatchString(j.RunID)) {
		return errors.New("invalid job identity")
	}
	if j.SchemaVersion != 0 && j.SchemaVersion != 1 {
		return errors.New("unsupported job schema")
	}
	if j.SchemaVersion == 1 {
		if !validSHA256(j.TaskVersion) || !validSHA256(j.CheckSHA256) || j.Settings.Name != j.Agent || j.Settings.Mode != "native" || j.Settings.Auth != "login" || j.EventSeq < 0 || j.Attempt < 0 || j.MaxAttempts < 0 || (j.MaxAttempts > 0 && j.Attempt > j.MaxAttempts) || j.AttemptTimeoutSeconds < 0 {
			return errors.New("invalid worker job contract")
		}
		if j.ResultCommitted && j.State != jobComplete && j.State != jobError && j.State != jobInterrupted {
			return errors.New("uncommitted job state has a result")
		}
		for _, artifact := range j.Artifacts {
			if !validSHA256(artifact.SHA256) || artifact.Bytes < 0 {
				return errors.New("invalid artifact checksum")
			}
		}
	}
	return nil
}

func (s webJobStore) load(tracesDir, outDir string) (map[string]*webJob, error) {
	jobs := map[string]*webJob{}
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return jobs, nil
	}
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".json")
		if !runIDArg.MatchString(id) || !e.Type().IsRegular() {
			return nil, fmt.Errorf("invalid job file %q", e.Name())
		}
		b, err := os.ReadFile(filepath.Join(s.dir, e.Name()))
		if err != nil {
			return nil, err
		}
		var j webJob
		if len(b) > 16<<20 || json.Unmarshal(b, &j) != nil || j.ID != id || validateWebJob(j) != nil || (j.Agent != "" && j.Agent != "claude-code" && j.Agent != "codex") {
			return nil, fmt.Errorf("invalid job record %q", e.Name())
		}
		switch j.State {
		case jobQueued, jobRunning, jobComplete, jobError, jobInterrupted:
		default:
			return nil, fmt.Errorf("invalid job state in %q", e.Name())
		}
		if j.SchemaVersion == 1 {
			changed := false
			if !j.ResultCommitted && j.ClaimID != "" && (j.State == jobComplete || j.State == jobError || j.State == jobInterrupted) && hasJobArtifact(j.Artifacts, "trace") {
				j.ResultCommitted = true
				changed = true
			}
			if j.MaxAttempts == 0 {
				j.MaxAttempts = defaultJobAttempts
				changed = true
			}
			if j.AttemptTimeoutSeconds == 0 {
				j.AttemptTimeoutSeconds = int64((20 * time.Minute).Seconds())
				changed = true
			}
			if j.State == jobRunning && j.Attempt == 0 {
				j.Attempt = 1
				changed = true
			}
			if j.State == jobRunning && j.AttemptDeadline == nil {
				deadline := time.Now().UTC().Add(time.Duration(j.AttemptTimeoutSeconds) * time.Second)
				j.AttemptDeadline = &deadline
				changed = true
			}
			if changed {
				if err := s.save(j); err != nil {
					return nil, fmt.Errorf("upgrade job %s: %w", j.ID, err)
				}
			}
		}
		// Running jobs keep their lease across a web restart. A worker can
		// finish its existing claim or reclaim the job when the lease expires.
		if j.State == jobRunning && j.RunID != "" {
			events, err := eventstore.Read(filepath.Join(tracesDir, j.RunID+".events.jsonl"))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
			for _, e := range events {
				if e.StreamID == j.RunID && e.Seq > j.EventSeq {
					j.EventSeq = e.Seq
				}
			}
			j.Artifacts = mergeJobArtifacts(j.Artifacts, jobArtifacts(tracesDir, outDir, j.RunID))
		}
		if j.SchemaVersion == 0 && j.State == jobRunning {
			if tr, err := readJobTrace(tracesDir, j.RunID); err == nil && tr.RunID == j.RunID && tr.TaskID == j.Task {
				finishWebJob(&j, tr, nil, tracesDir, outDir)
			} else {
				interruptWebJob(&j)
				j.Artifacts = withoutJobArtifact(jobArtifacts(tracesDir, outDir, j.RunID), "trace")
			}
			if err := s.save(j); err != nil {
				return nil, fmt.Errorf("recover legacy job %s: %w", j.ID, err)
			}
		}
		jobs[id] = &j
	}
	return jobs, nil
}

func readJobTrace(dir, id string) (*trace.Trace, error) {
	f, err := os.Open(filepath.Join(dir, id+".json"))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return trace.Decode(io.LimitReader(f, 16<<20))
}

func jobArtifacts(tracesDir, outDir, runID string) []webJobArtifact {
	if runID == "" || !runIDArg.MatchString(runID) {
		return nil
	}
	base := "/api/runs/" + runID
	var artifacts []webJobArtifact
	for _, item := range []struct{ kind, path, url string }{
		{"events", filepath.Join(tracesDir, runID+".events.jsonl"), base + "/events"},
		{"trace", filepath.Join(tracesDir, runID+".json"), base},
	} {
		if info, err := os.Stat(item.path); err == nil && info.Mode().IsRegular() {
			b, err := os.ReadFile(item.path)
			if err == nil {
				sum := sha256.Sum256(b)
				artifacts = append(artifacts, webJobArtifact{Kind: item.kind, URL: item.url, SHA256: hex.EncodeToString(sum[:]), Bytes: info.Size()})
			}
		}
	}
	for _, name := range []string{"pending.patch", "approved.patch"} {
		if info, err := os.Stat(filepath.Join(outDir, runID, name)); err == nil && info.Mode().IsRegular() {
			b, err := os.ReadFile(filepath.Join(outDir, runID, name))
			if err != nil {
				break
			}
			sum := sha256.Sum256(b)
			artifacts = append(artifacts, webJobArtifact{Kind: "patch", URL: base + "/patch", SHA256: hex.EncodeToString(sum[:]), Bytes: info.Size()})
			break
		}
	}
	return artifacts
}

func hasJobArtifact(artifacts []webJobArtifact, kind string) bool {
	for _, a := range artifacts {
		if a.Kind == kind {
			return true
		}
	}
	return false
}

func withoutJobArtifact(artifacts []webJobArtifact, kind string) []webJobArtifact {
	kept := artifacts[:0]
	for _, a := range artifacts {
		if a.Kind != kind {
			kept = append(kept, a)
		}
	}
	return kept
}

func finishWebJob(j *webJob, tr *trace.Trace, writeErr error, tracesDir, outDir string) {
	if tr != nil {
		j.RunID = tr.RunID
		j.Error = tr.Error
		if writeErr == nil {
			j.ResultCommitted = true
		}
	}
	j.State = jobComplete
	if tr == nil || tr.ExitReason == trace.ReasonError || writeErr != nil {
		j.State = jobError
	}
	if writeErr != nil {
		j.Error = writeErr.Error()
	}
	if j.State == jobError && j.Error == "" {
		j.Error = "experiment failed"
	}
	if j.CancelRequested && (tr == nil || tr.ExitReason == trace.ReasonError) {
		j.State = jobInterrupted
		j.Error = "Experiment cancelled. Any completed events and artifacts remain available."
	}
	now := time.Now().UTC()
	j.EndedAt = &now
	j.Artifacts = mergeJobArtifacts(j.Artifacts, jobArtifacts(tracesDir, outDir, j.RunID))
	if writeErr != nil {
		j.Artifacts = withoutJobArtifact(j.Artifacts, "trace")
	}
}

func mergeJobArtifacts(existing, current []webJobArtifact) []webJobArtifact {
	for _, a := range existing {
		if a.Kind != "output" {
			continue
		}
		found := false
		for _, b := range current {
			if b.Kind == a.Kind && b.Path == a.Path {
				found = true
				break
			}
		}
		if !found {
			current = append(current, a)
		}
	}
	return current
}

func interruptWebJob(j *webJob) {
	j.State = jobInterrupted
	j.Error = "APG stopped before this experiment produced a final trace. Existing events remain available."
	now := time.Now().UTC()
	j.EndedAt = &now
}

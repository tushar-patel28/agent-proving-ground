package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

const (
	jobRunning     = "running"
	jobComplete    = "complete"
	jobError       = "error"
	jobInterrupted = "interrupted"
)

type webJobArtifact struct {
	Kind string `json:"kind"`
	URL  string `json:"url"`
}

type webJob struct {
	ID         string           `json:"id"`
	Task       string           `json:"task"`
	Agent      string           `json:"agent,omitempty"`
	State      string           `json:"state"`
	StartedAt  time.Time        `json:"started_at"`
	EndedAt    *time.Time       `json:"ended_at,omitempty"`
	RunID      string           `json:"run_id,omitempty"`
	Model      string           `json:"model,omitempty"`
	MaxCostUSD float64          `json:"max_cost_usd,omitempty"`
	Artifacts  []webJobArtifact `json:"artifacts,omitempty"`
	Error      string           `json:"error,omitempty"`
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
	if !runIDArg.MatchString(j.ID) || !runIDArg.MatchString(j.Task) || (j.RunID != "" && !runIDArg.MatchString(j.RunID)) {
		return errors.New("invalid job identity")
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
		if len(b) > 1<<20 || json.Unmarshal(b, &j) != nil || j.ID != id || !runIDArg.MatchString(j.Task) || (j.RunID != "" && !runIDArg.MatchString(j.RunID)) || (j.Agent != "" && j.Agent != "claude-code" && j.Agent != "codex") {
			return nil, fmt.Errorf("invalid job record %q", e.Name())
		}
		switch j.State {
		case jobRunning, jobComplete, jobError, jobInterrupted:
		default:
			return nil, fmt.Errorf("invalid job state in %q", e.Name())
		}
		if j.State == jobRunning {
			j.Artifacts = jobArtifacts(tracesDir, outDir, j.RunID)
			if hasJobArtifact(j.Artifacts, "trace") {
				tr, err := readJobTrace(tracesDir, j.RunID)
				if err == nil && tr.RunID == j.RunID && tr.TaskID == j.Task {
					finishWebJob(&j, tr, nil, tracesDir, outDir)
				} else {
					interruptWebJob(&j)
					j.Artifacts = withoutJobArtifact(j.Artifacts, "trace")
				}
			} else {
				interruptWebJob(&j)
			}
			if err := s.save(j); err != nil {
				return nil, fmt.Errorf("recover job %s: %w", j.ID, err)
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
			artifacts = append(artifacts, webJobArtifact{Kind: item.kind, URL: item.url})
		}
	}
	for _, name := range []string{"pending.patch", "approved.patch"} {
		if info, err := os.Stat(filepath.Join(outDir, runID, name)); err == nil && info.Mode().IsRegular() {
			artifacts = append(artifacts, webJobArtifact{Kind: "patch", URL: base + "/patch"})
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
	now := time.Now().UTC()
	j.EndedAt = &now
	j.Artifacts = jobArtifacts(tracesDir, outDir, j.RunID)
	if writeErr != nil {
		j.Artifacts = withoutJobArtifact(j.Artifacts, "trace")
	}
}

func interruptWebJob(j *webJob) {
	j.State = jobInterrupted
	j.Error = "APG stopped before this experiment produced a final trace. Existing events remain available."
	now := time.Now().UTC()
	j.EndedAt = &now
}

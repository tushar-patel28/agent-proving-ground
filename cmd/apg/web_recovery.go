package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/tushar-patel28/agent-proving-ground/internal/eventstore"
)

// recoverJobs is the server's lease reaper. It runs at startup, on a timer,
// and before claims or reads, so recovery does not depend on another worker.
func (a *webApp) recoverJobs(now time.Time) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.recoverJobsLocked(now)
}

func (a *webApp) recoverJobsLocked(now time.Time) error {
	for _, j := range a.jobs {
		if j.State != jobRunning {
			continue
		}
		leaseExpired := j.LeaseUntil == nil || !j.LeaseUntil.After(now)
		deadlineExpired := j.AttemptDeadline != nil && !j.AttemptDeadline.After(now)
		if !leaseExpired && !deadlineExpired {
			continue
		}
		old := *j
		if j.MaxAttempts == 0 {
			j.MaxAttempts = defaultJobAttempts
		}
		if j.Attempt == 0 {
			j.Attempt = 1
		} // records written before attempt counters
		if j.RunID != "" {
			path := filepath.Join(a.tracesDir, j.RunID+".events.jsonl")
			events, err := eventstore.Read(path)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				*j = old
				return err
			}
			for _, e := range events {
				if e.StreamID == j.RunID && e.Seq > j.EventSeq {
					j.EventSeq = e.Seq
				}
			}
			j.Artifacts = mergeJobArtifacts(j.Artifacts, jobArtifacts(a.tracesDir, a.outDir, j.RunID))
		}
		reason := "worker heartbeat timed out"
		if deadlineExpired {
			reason = "experiment attempt exceeded its time limit"
		}
		if j.CancelRequested {
			j.State = jobInterrupted
			j.Error = "Experiment cancelled; the worker stopped responding. Received evidence remains available."
			ended := now
			j.EndedAt = &ended
		} else if j.Attempt >= j.MaxAttempts {
			j.State = jobError
			j.Error = fmt.Sprintf("%s; job exhausted %d attempts. Received evidence remains available.", reason, j.MaxAttempts)
			ended := now
			j.EndedAt = &ended
		} else {
			if j.RunID != "" {
				j.Attempts = append(j.Attempts, jobAttempt{RunID: j.RunID, EventSeq: j.EventSeq, Artifacts: j.Artifacts, Reason: reason, EndedAt: now})
			}
			j.State = jobQueued
			j.RunID = ""
			j.EventSeq = 0
			j.Artifacts = nil
			j.Error = fmt.Sprintf("%s; queued for attempt %d of %d", reason, j.Attempt+1, j.MaxAttempts)
		}
		j.ClaimID = ""
		j.WorkerID = ""
		j.LeaseUntil = nil
		j.AttemptDeadline = nil
		if err := a.jobStore.save(*j); err != nil {
			*j = old
			return fmt.Errorf("recover job %s: %w", j.ID, err)
		}
	}
	return nil
}

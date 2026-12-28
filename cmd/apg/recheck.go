package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/tushar-patel28/agent-proving-ground/internal/sandbox"
	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

const recheckUsage = "usage: apg recheck <run-id> [--tasks dir] [--traces dir] [--out dir] [--check path]"

func recheckMain(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || !runIDArg.MatchString(args[0]) {
		fmt.Fprintln(stderr, recheckUsage)
		return exitError
	}
	runID := args[0]
	fs := flag.NewFlagSet("recheck", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	tasksDir := fs.String("tasks", "tasks", "task definitions")
	tracesDir := fs.String("traces", "traces", "run traces")
	outDir := fs.String("out", "out", "saved output")
	checkPath := fs.String("check", "", "alternative checker script")
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 0 {
		fmt.Fprintln(stderr, recheckUsage)
		return exitError
	}
	ctx, cancelSignals := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancelSignals()
	ctx, cancel := context.WithTimeout(ctx, setupTimeout+checkTimeout)
	defer cancel()
	r, err := recheckRun(ctx, runID, *tasksDir, *tracesDir, *outDir, *checkPath)
	if err != nil {
		fmt.Fprintln(stderr, "apg recheck:", err)
		return exitError
	}
	fmt.Fprintf(stdout, "%s  %s  task=%s  task_version=%s  evaluator_version=%s\n", r.ID, r.Verdict, r.TaskID, r.TaskVersion[:12], r.EvaluatorVersion[:12])
	if r.Verdict == trace.VerdictPass {
		return exitPass
	}
	return exitFail
}

func recheckRun(ctx context.Context, runID, tasksDir, tracesDir, outDir, alternativeCheck string) (evaluationRecord, error) {
	m, err := readEvaluationManifest(filepath.Join(outDir, runID, "evaluation-manifest.json"))
	if err != nil {
		return evaluationRecord{}, fmt.Errorf("saved snapshot manifest unavailable: %w", err)
	}
	if m.RunID != runID {
		return evaluationRecord{}, errors.New("snapshot manifest belongs to another run")
	}
	tr, err := readJobTrace(tracesDir, runID)
	if err != nil || tr.RunID != runID || tr.TaskID != m.TaskID {
		return evaluationRecord{}, errors.New("matching final run trace is unavailable")
	}
	snapshot := filepath.Join(outDir, runID, "snapshot")
	digest, err := snapshotVersion(snapshot)
	if err != nil || digest != m.SnapshotSHA256 {
		return evaluationRecord{}, errors.New("saved snapshot is missing or has changed")
	}
	if len(m.TaskID) < 3 {
		return evaluationRecord{}, errors.New("invalid task identity")
	}
	tk, err := findTask(tasksDir, m.TaskID[:3])
	if err != nil || tk.ID != m.TaskID {
		return evaluationRecord{}, errors.New("original task definition is unavailable")
	}
	version, err := taskVersion(tk)
	if err != nil || version != m.TaskVersion {
		return evaluationRecord{}, errors.New("task definition changed; recheck requires the original contract and baseline repository")
	}
	check := tk.Check
	if alternativeCheck != "" {
		check = alternativeCheck
	}
	return evaluateSavedSnapshot(ctx, m, snapshot, check, outDir)
}

func evaluateSavedSnapshot(ctx context.Context, m evaluationManifest, snapshot, check, outDir string) (evaluationRecord, error) {
	if digest, err := snapshotVersion(snapshot); err != nil || digest != m.SnapshotSHA256 {
		return evaluationRecord{}, errors.New("saved snapshot is missing or has changed")
	}
	checkBytes, err := os.ReadFile(check)
	if err != nil || len(checkBytes) == 0 || len(checkBytes) > 1<<20 {
		return evaluationRecord{}, errors.New("evaluator check is missing, empty, or too large")
	}
	imageID, err := sandbox.ImageID(ctx, "apg-sandbox:dev")
	if err != nil {
		return evaluationRecord{}, fmt.Errorf("evaluator image: %w", err)
	}
	// Run exactly the checked bytes, even if the source script changes later.
	f, err := os.CreateTemp(filepath.Join(outDir, m.RunID), ".recheck-*.sh")
	if err != nil {
		return evaluationRecord{}, err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(checkBytes); err != nil {
		f.Close()
		return evaluationRecord{}, err
	}
	if err := f.Close(); err != nil {
		return evaluationRecord{}, err
	}
	suffix := make([]byte, 6)
	if _, err := rand.Read(suffix); err != nil {
		return evaluationRecord{}, err
	}
	evaluator := &sandbox.Docker{Name: "apg-recheck-" + hex.EncodeToString(suffix), Image: imageID}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_, _ = evaluator.Stop(cleanup)
	}()
	outcome, runErr := evaluateSnapshot(ctx, evaluator, snapshot, f.Name(), func(string, ...sandbox.Result) {})
	if after, err := snapshotVersion(snapshot); err != nil || after != m.SnapshotSHA256 {
		return evaluationRecord{}, errors.New("saved snapshot changed during recheck")
	}
	record, err := newEvaluationRecord(m, checkBytes, imageID, false, outcome.Check, outcome.Runs, outcome.Verdict, runErr)
	if err != nil {
		return evaluationRecord{}, err
	}
	if err := saveEvaluationRecord(outDir, record, checkBytes); err != nil {
		return evaluationRecord{}, err
	}
	if runErr != nil {
		return record, runErr
	}
	return record, nil
}

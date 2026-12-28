package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
)

const observedEvalUsage = "usage: apg evaluate-observed <session-id> <task-number> [--tasks dir] [--observed dir] [--check path]"

func evaluateObservedMain(args []string, stdout, stderr io.Writer) int {
	if len(args) < 2 || !observedIDArg.MatchString(args[0]) || !taskNumber.MatchString(args[1]) {
		fmt.Fprintln(stderr, observedEvalUsage)
		return exitError
	}
	fs := flag.NewFlagSet("evaluate-observed", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	tasksDir := fs.String("tasks", "tasks", "task definitions")
	observedDir := fs.String("observed", observedDefault, "observed sessions")
	check := fs.String("check", "", "alternative checker")
	if err := fs.Parse(args[2:]); err != nil || fs.NArg() != 0 {
		fmt.Fprintln(stderr, observedEvalUsage)
		return exitError
	}
	ctx, cancelSignals := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancelSignals()
	ctx, cancel := context.WithTimeout(ctx, setupTimeout+checkTimeout)
	defer cancel()
	r, err := evaluateObserved(ctx, args[0], args[1], *tasksDir, *observedDir, *check)
	if err != nil {
		fmt.Fprintln(stderr, "apg evaluate-observed:", err)
		return exitError
	}
	fmt.Fprintf(stdout, "%s  observed-check=%s  task=%s  evaluator_version=%s\n", r.ID, r.Verdict, r.TaskID, r.EvaluatorVersion[:12])
	if r.Verdict == "PASS" {
		return exitPass
	}
	return exitFail
}

func evaluateObserved(ctx context.Context, id, taskNumber, tasksDir, observedDir, alternativeCheck string) (evaluationRecord, error) {
	if !observedIDArg.MatchString(id) {
		return evaluationRecord{}, errors.New("invalid observed session ID")
	}
	s, err := readObserved(observedDir, id, false)
	if err != nil || !s.Ended {
		return evaluationRecord{}, errors.New("observed session has not ended")
	}
	tk, err := findTask(tasksDir, taskNumber)
	if err != nil {
		return evaluationRecord{}, err
	}
	sessionDir := filepath.Join(observedDir, id)
	events, err := readObservedEvents(sessionDir, id)
	if err != nil {
		return evaluationRecord{}, err
	}
	var startName, endName string
	for _, e := range events {
		if e.Event == "SessionStart" && safeSnapshotName(e.Snapshot) {
			startName, endName = e.Snapshot, ""
		}
		if e.Event == "SessionEnd" && safeSnapshotName(e.Snapshot) {
			endName = e.Snapshot
		}
	}
	if startName == "" || endName == "" {
		return evaluationRecord{}, errors.New("session start and final snapshots are required")
	}
	start, err := readWorkspaceSnapshot(sessionDir, startName)
	if err != nil {
		return evaluationRecord{}, err
	}
	end, err := readWorkspaceSnapshot(sessionDir, endName)
	if err != nil {
		return evaluationRecord{}, err
	}
	startFiles := filepath.Join(sessionDir, "workspace", startName, "files")
	endFiles := filepath.Join(sessionDir, "workspace", endName, "files")
	if err := verifyObservedFiles(start, startFiles); err != nil {
		return evaluationRecord{}, fmt.Errorf("session start is not eligible: %w", err)
	}
	if err := verifyObservedFiles(end, endFiles); err != nil {
		return evaluationRecord{}, fmt.Errorf("session end is not eligible: %w", err)
	}
	baseline, err := snapshotVersion(tk.Repo)
	if err != nil {
		return evaluationRecord{}, err
	}
	startVersion, err := snapshotVersion(startFiles)
	if err != nil || startVersion != baseline {
		return evaluationRecord{}, errors.New("observed session did not start from the selected task baseline")
	}
	m, err := newEvaluationManifest(tk, tasksDir, endFiles, id)
	if err != nil {
		return evaluationRecord{}, err
	}
	m.Source = "observed"
	manifestPath := filepath.Join(sessionDir, "evaluation-manifest.json")
	if old, err := readEvaluationManifest(manifestPath); err == nil {
		if old.Source != "observed" || old.TaskID != m.TaskID || old.TaskVersion != m.TaskVersion || old.SnapshotSHA256 != m.SnapshotSHA256 {
			return evaluationRecord{}, errors.New("observed evaluation input changed since the first check")
		}
		m = old
	} else if errors.Is(err, os.ErrNotExist) {
		if err := writeExclusiveJSON(manifestPath, m); err != nil {
			return evaluationRecord{}, err
		}
	} else {
		return evaluationRecord{}, err
	}
	check := tk.Check
	if alternativeCheck != "" {
		check = alternativeCheck
	}
	return evaluateSavedSnapshot(ctx, m, endFiles, check, observedDir)
}

func verifyObservedFiles(s observedSnapshot, filesDir string) error {
	if !s.Complete || len(s.Files) == 0 {
		return errors.New("capture is incomplete")
	}
	for name, file := range s.Files {
		if !safeObservedPath(name) || !file.Tracked || !file.Copied {
			return errors.New("untracked or uncopied file content is present")
		}
		data, err := os.ReadFile(filepath.Join(filesDir, name))
		if err != nil || hashBytes(data) != file.Hash {
			return errors.New("frozen file content is missing or changed")
		}
	}
	count := 0
	err := filepath.WalkDir(filesDir, func(_ string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !e.IsDir() {
			if !e.Type().IsRegular() {
				return errors.New("unsupported frozen file")
			}
			count++
		}
		return nil
	})
	if err != nil || count != len(s.Files) {
		return errors.New("frozen file set does not match its manifest")
	}
	return nil
}

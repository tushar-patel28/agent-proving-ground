package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

// These records are separate from the immutable v1 execution trace. A new
// evaluator creates a new finding instead of changing a historical verdict.
type evaluationManifest struct {
	SchemaVersion  int       `json:"schema_version"`
	RunID          string    `json:"run_id"`
	Source         string    `json:"source"`
	TaskID         string    `json:"task_id"`
	TaskVersion    string    `json:"task_version"`
	TaskSetVersion string    `json:"task_set_version"`
	SnapshotSHA256 string    `json:"snapshot_sha256"`
	CapturedAt     time.Time `json:"captured_at"`
}

type evaluationRecord struct {
	SchemaVersion    int              `json:"schema_version"`
	ID               string           `json:"id"`
	RunID            string           `json:"run_id"`
	Source           string           `json:"source"`
	TaskID           string           `json:"task_id"`
	TaskVersion      string           `json:"task_version"`
	TaskSetVersion   string           `json:"task_set_version"`
	SnapshotSHA256   string           `json:"snapshot_sha256"`
	EvaluatorVersion string           `json:"evaluator_version"`
	EvaluatorImage   string           `json:"evaluator_image"`
	CheckSHA256      string           `json:"check_sha256"`
	Original         bool             `json:"original"`
	CreatedAt        time.Time        `json:"created_at"`
	Check            trace.Check      `json:"check"`
	CheckRuns        []trace.CheckRun `json:"check_runs"`
	Verdict          string           `json:"verdict,omitempty"`
	Error            string           `json:"error,omitempty"`
}

func hashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// fingerprintFiles binds each relative path and its content. File order and
// platform directory traversal order do not affect the result.
func fingerprintFiles(root string, include func(string) bool) (string, error) {
	var paths []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if include(rel) {
			if !entry.Type().IsRegular() {
				return fmt.Errorf("unsupported file in versioned input: %s", path)
			}
			paths = append(paths, rel)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(paths)
	h := sha256.New()
	for _, rel := range paths {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%d:%s:%d:", len(rel), rel, len(b))
		if _, err := h.Write(b); err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func taskVersion(tk task) (string, error) {
	return fingerprintFiles(tk.Dir, func(rel string) bool { return rel == "contract.json" || strings.HasPrefix(rel, "repo/") })
}

func taskSetVersion(tasksDir string) (string, error) {
	return fingerprintFiles(tasksDir, func(rel string) bool {
		return rel == "split.json" || strings.HasSuffix(rel, "/contract.json") || strings.Contains(rel, "/repo/")
	})
}

func snapshotVersion(dir string) (string, error) {
	return fingerprintFiles(dir, func(string) bool { return true })
}

func evaluatorVersion(check []byte, imageID string) string {
	return hashBytes([]byte("apg-evaluator-v1\x00" + hashBytes(check) + "\x00" + imageID))
}

func newEvaluationManifest(tk task, tasksDir, snapshot, runID string) (evaluationManifest, error) {
	taskID, err := taskVersion(tk)
	if err != nil {
		return evaluationManifest{}, err
	}
	setID, err := taskSetVersion(tasksDir)
	if err != nil {
		return evaluationManifest{}, err
	}
	snapshotID, err := snapshotVersion(snapshot)
	if err != nil {
		return evaluationManifest{}, err
	}
	return evaluationManifest{SchemaVersion: 1, RunID: runID, Source: "controlled", TaskID: tk.ID, TaskVersion: taskID, TaskSetVersion: setID, SnapshotSHA256: snapshotID, CapturedAt: time.Now().UTC()}, nil
}

func newEvaluationRecord(m evaluationManifest, check []byte, imageID string, original bool, outcome trace.Check, runs []trace.CheckRun, verdict string, runErr error) (evaluationRecord, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return evaluationRecord{}, err
	}
	return evaluationRecord{SchemaVersion: 1, ID: hex.EncodeToString(b), RunID: m.RunID, Source: m.Source, TaskID: m.TaskID, TaskVersion: m.TaskVersion, TaskSetVersion: m.TaskSetVersion, SnapshotSHA256: m.SnapshotSHA256, EvaluatorVersion: evaluatorVersion(check, imageID), EvaluatorImage: imageID, CheckSHA256: hashBytes(check), Original: original, CreatedAt: time.Now().UTC(), Check: outcome, CheckRuns: runs, Verdict: verdict, Error: errorText(runErr)}, nil
}

func writeExclusiveJSON(path string, value any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".record-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := json.NewEncoder(f).Encode(value); err != nil {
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
	if err := os.Link(f.Name(), path); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func readEvaluationManifest(path string) (evaluationManifest, error) {
	f, err := os.Open(path)
	if err != nil {
		return evaluationManifest{}, err
	}
	defer f.Close()
	var m evaluationManifest
	if err := json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&m); err != nil {
		return m, err
	}
	if m.SchemaVersion != 1 || m.RunID == "" || (m.Source != "controlled" && m.Source != "observed") || m.TaskID == "" || m.TaskVersion == "" || m.SnapshotSHA256 == "" {
		return m, errors.New("invalid evaluation manifest")
	}
	return m, nil
}

func saveEvaluationRecord(outDir string, r evaluationRecord, check []byte) error {
	dir := filepath.Join(outDir, r.RunID, "evaluations")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// Preserve the precise checker used, including for the original verdict.
	checkPath := filepath.Join(dir, r.ID+".check.sh")
	f, err := os.OpenFile(checkPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(check); err != nil {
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
	return writeExclusiveJSON(filepath.Join(dir, r.ID+".json"), r)
}

func listEvaluationRecords(outDir, runID string) ([]evaluationRecord, error) {
	if !runIDArg.MatchString(runID) {
		return nil, errors.New("invalid run ID")
	}
	dir := filepath.Join(outDir, runID, "evaluations")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []evaluationRecord{}, nil
	}
	if err != nil {
		return nil, err
	}
	var records []evaluationRecord
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") || !e.Type().IsRegular() {
			continue
		}
		f, err := os.Open(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		var r evaluationRecord
		err = json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&r)
		f.Close()
		if err != nil || r.SchemaVersion != 1 || r.RunID != runID || (r.Source != "controlled" && r.Source != "observed") || r.ID+".json" != e.Name() {
			return nil, fmt.Errorf("invalid evaluation record: %s", e.Name())
		}
		check, err := os.ReadFile(filepath.Join(dir, r.ID+".check.sh"))
		if err != nil || hashBytes(check) != r.CheckSHA256 || evaluatorVersion(check, r.EvaluatorImage) != r.EvaluatorVersion {
			return nil, fmt.Errorf("evaluator bytes do not match record: %s", e.Name())
		}
		records = append(records, r)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].CreatedAt.Before(records[j].CreatedAt) })
	return records, nil
}

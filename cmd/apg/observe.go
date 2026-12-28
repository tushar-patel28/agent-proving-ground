package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/tushar-patel28/agent-proving-ground/internal/eventstore"
)

const observedDefault = "observed"

// Hook input is supplied by Claude Code. Keep only fields needed for the
// dashboard; prompts, transcripts, and authentication settings are not read.
type claudeHookInput struct {
	SessionID string          `json:"session_id"`
	CWD       string          `json:"cwd"`
	Event     string          `json:"hook_event_name"`
	ToolName  string          `json:"tool_name"`
	ToolID    string          `json:"tool_use_id"`
	ToolInput json.RawMessage `json:"tool_input"`
	Response  json.RawMessage `json:"tool_response"`
	IsError   bool            `json:"is_error"`
	Reason    string          `json:"reason"`
}

type observedEvent struct {
	ID         string    `json:"id,omitempty"`
	ParentID   string    `json:"parent_id,omitempty"`
	At         time.Time `json:"at"`
	Event      string    `json:"event"`
	Tool       string    `json:"tool,omitempty"`
	ToolID     string    `json:"tool_id,omitempty"`
	Input      string    `json:"input,omitempty"`
	Output     string    `json:"output,omitempty"`
	IsError    bool      `json:"is_error,omitempty"`
	Reason     string    `json:"reason,omitempty"`
	Project    string    `json:"project"`
	SessionID  string    `json:"session_id"`
	Snapshot   string    `json:"snapshot,omitempty"`
	Changes    []string  `json:"changes,omitempty"`
	ChangeNote string    `json:"change_note,omitempty"`
}

type observedSession struct {
	ID         string          `json:"id"`
	SessionID  string          `json:"session_id"`
	Project    string          `json:"project"`
	StartedAt  time.Time       `json:"started_at"`
	LastAt     time.Time       `json:"last_at"`
	Ended      bool            `json:"ended"`
	Events     []observedEvent `json:"events,omitempty"`
	Patch      string          `json:"patch,omitempty"`
	Changes    []string        `json:"changes,omitempty"`
	ChangeNote string          `json:"change_note,omitempty"`
}

var observedIDArg = regexp.MustCompile(`^[0-9a-f]{64}$`)
var observedTokenPattern = regexp.MustCompile(`sk-ant-[A-Za-z0-9_-]+|github_pat_[A-Za-z0-9_]+|ghp_[A-Za-z0-9]+`)

func observedID(sessionID string) string {
	sum := sha256.Sum256([]byte(sessionID))
	return hex.EncodeToString(sum[:])
}

func observedText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	s := string(raw)
	if key := os.Getenv("ANTHROPIC_API_KEY"); key != "" {
		s = strings.ReplaceAll(s, key, "[REDACTED]")
	}
	s = observedTokenPattern.ReplaceAllString(s, "[REDACTED]")
	if len(s) > 8192 {
		s = s[:8192] + " [truncated]"
	}
	return s
}

func observeHookMain(args []string, input io.Reader, stderr io.Writer) int {
	fs := flag.NewFlagSet("observe-hook", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dataDir := fs.String("data", "", "")
	project := fs.String("project", "", "")
	if fs.Parse(args) != nil || fs.NArg() != 0 || *dataDir == "" || *project == "" {
		fmt.Fprintln(stderr, "usage: apg observe-hook --data dir --project dir")
		return exitFail // A failed observer must not block Claude Code.
	}
	if err := recordObserved(*dataDir, *project, input); err != nil {
		fmt.Fprintln(stderr, "apg observe-hook:", err)
		return exitFail
	}
	return exitPass
}

func recordObserved(dataDir, project string, input io.Reader) error {
	var h claudeHookInput
	dec := json.NewDecoder(io.LimitReader(input, 128<<10))
	if err := dec.Decode(&h); err != nil {
		return fmt.Errorf("invalid hook input: %w", err)
	}
	if len(h.SessionID) == 0 || len(h.SessionID) > 256 {
		return errors.New("missing or invalid session ID")
	}
	switch h.Event {
	case "SessionStart", "PostToolUse", "PostToolUseFailure", "SessionEnd":
	default:
		return errors.New("unsupported hook event")
	}
	if h.Event == "PostToolUse" || h.Event == "PostToolUseFailure" {
		if h.ToolName == "" {
			return errors.New("tool name missing")
		}
	}
	project, err := filepath.Abs(project)
	if err != nil {
		return err
	}
	if h.CWD != "" {
		cwd, err := filepath.Abs(h.CWD)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(project, cwd)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return errors.New("hook cwd is outside connected project")
		}
	}
	e := observedEvent{At: time.Now().UTC(), Event: h.Event, Tool: h.ToolName, ToolID: h.ToolID, Input: observedText(h.ToolInput), Output: observedText(h.Response), IsError: h.IsError || h.Event == "PostToolUseFailure", Reason: h.Reason, Project: project, SessionID: h.SessionID}
	if h.Event != "PostToolUse" && h.Event != "PostToolUseFailure" {
		e.Input, e.Output = "", ""
	}
	dir := filepath.Join(dataDir, observedID(h.SessionID))
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return err
	}
	name := e.At.Format("20060102T150405.000000000") + "-" + hex.EncodeToString(b) + ".json"
	snapshotName := strings.TrimSuffix(name, ".json")
	if h.Event == "SessionStart" || h.Event == "SessionEnd" {
		kind := "start"
		if h.Event == "SessionEnd" {
			kind = "end"
		}
		snapshot, snapErr := saveWorkspaceSnapshot(project, dir, snapshotName, kind)
		if snapErr != nil {
			e.ChangeNote = "Workspace snapshot unavailable: " + snapErr.Error()
		} else {
			e.Snapshot = snapshotName
			if !snapshot.Complete {
				e.ChangeNote = strings.Join(snapshot.Notes, "; ")
			}
		}
	}
	if h.Event == "PostToolUse" || h.Event == "PostToolUseFailure" || h.Event == "SessionEnd" {
		startName := latestStartSnapshot(dir)
		if startName == "" {
			e.ChangeNote = "Session-start baseline unavailable; changes cannot be compared"
		} else {
			baseline, baseErr := readWorkspaceSnapshot(dir, startName)
			current := observedSnapshot{}
			var currentErr error
			if h.Event == "SessionEnd" && e.Snapshot != "" {
				current, currentErr = readWorkspaceSnapshot(dir, e.Snapshot)
			} else {
				current, currentErr = captureWorkspace(project, "", "checkpoint", false)
			}
			if baseErr == nil && currentErr == nil {
				e.Changes = changedSince(baseline, current)
				if !baseline.Complete || !current.Complete {
					e.ChangeNote = "Capture limit reached; changed-file list may be incomplete"
				}
			} else {
				e.ChangeNote = "Workspace checkpoint unavailable"
			}
		}
	}
	streamID := observedID(h.SessionID)
	record, err := eventstore.New(streamID, "observed:claude-code-hook", h.Event, e)
	if err != nil {
		return err
	}
	if h.Event != "SessionStart" {
		record.ParentID = latestStartEventID(dir)
	}
	f, err := os.OpenFile(filepath.Join(dir, "events.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	writeErr := eventstore.Append(f, record)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

func readObserved(dataDir, id string, details bool) (observedSession, error) {
	if !observedIDArg.MatchString(id) {
		return observedSession{}, errors.New("invalid observed session ID")
	}
	dir := filepath.Join(dataDir, id)
	events, err := readObservedEvents(dir, id)
	if err != nil {
		return observedSession{}, err
	}
	var s observedSession
	s.ID = id
	var lastEvent string
	for _, e := range events {
		if s.SessionID == "" || e.At.Before(s.StartedAt) {
			s.SessionID, s.Project, s.StartedAt = e.SessionID, e.Project, e.At
		}
		if e.At.After(s.LastAt) {
			s.LastAt = e.At
			lastEvent = e.Event
		}
		if details {
			s.Events = append(s.Events, e)
		}
	}
	if s.SessionID == "" {
		return observedSession{}, errors.New("no valid observed events")
	}
	s.Ended = lastEvent == "SessionEnd"
	if details {
		sort.Slice(s.Events, func(i, j int) bool { return s.Events[i].At.Before(s.Events[j].At) })
		var startName, endName string
		for _, e := range s.Events {
			if e.Event == "SessionStart" && e.Snapshot != "" {
				startName = e.Snapshot
				endName = ""
			}
			if e.Event == "SessionEnd" && e.Snapshot != "" {
				endName = e.Snapshot
			}
			if e.Event == "PostToolUse" || e.Event == "PostToolUseFailure" || e.Event == "SessionEnd" {
				s.Changes = e.Changes
				s.ChangeNote = e.ChangeNote
			}
		}
		if len(s.Events) > 1000 {
			s.Events = s.Events[len(s.Events)-1000:]
		}
		if startName != "" && endName != "" && s.Ended {
			s.Patch = snapshotDiff(dir, startName, endName)
		} else if startName != "" {
			s.Patch = "Tracked-file diff is captured when the session ends. Changed-file checkpoints appear below."
		} else {
			s.Patch = "Session-start baseline unavailable."
		}
	}
	return s, nil
}

// Older observed sessions used one JSON file per hook. Read both formats so
// existing evidence remains visible after the journal migration.
func readObservedEvents(dir, id string) ([]observedEvent, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var events []observedEvent
	journal, err := eventstore.Read(filepath.Join(dir, "events.jsonl"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, record := range journal {
		if record.StreamID != id {
			continue
		}
		var e observedEvent
		if json.Unmarshal(record.Data, &e) == nil && e.SessionID != "" && observedID(e.SessionID) == id {
			e.ID, e.ParentID = record.ID, record.ParentID
			events = append(events, e)
		}
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		f, err := os.Open(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		var e observedEvent
		err = json.NewDecoder(io.LimitReader(f, 32<<10)).Decode(&e)
		f.Close()
		if err == nil && e.SessionID != "" && observedID(e.SessionID) == id {
			events = append(events, e)
		}
	}
	sort.Slice(events, func(i, j int) bool { return events[i].At.Before(events[j].At) })
	return events, nil
}

func latestStartEventID(dir string) string {
	events, err := readObservedEvents(dir, filepath.Base(dir))
	if err != nil {
		return ""
	}
	id := ""
	for _, e := range events {
		if e.Event == "SessionStart" {
			id = e.ID
		}
	}
	return id
}

type boundedOutput struct {
	buf       bytes.Buffer
	truncated bool
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	n := len(p)
	space := (2 << 20) - b.buf.Len()
	if space < n {
		b.truncated = true
		if space > 0 {
			_, _ = b.buf.Write(p[:space])
		}
		return n, nil
	}
	_, _ = b.buf.Write(p)
	return n, nil
}

func listObserved(dataDir string) ([]observedSession, error) {
	entries, err := os.ReadDir(dataDir)
	if errors.Is(err, os.ErrNotExist) {
		return []observedSession{}, nil
	}
	if err != nil {
		return nil, err
	}
	sessions := []observedSession{}
	for _, entry := range entries {
		if !entry.IsDir() || !observedIDArg.MatchString(entry.Name()) {
			continue
		}
		s, err := readObserved(dataDir, entry.Name(), false)
		if err == nil {
			sessions = append(sessions, s)
		}
	}
	sort.Slice(sessions, func(i, j int) bool { return sessions[i].LastAt.After(sessions[j].LastAt) })
	if len(sessions) > 100 {
		sessions = sessions[:100]
	}
	return sessions, nil
}

// Connect only the requested project's local settings. Existing settings and
// hooks are retained, and repeating the action is idempotent.
func attachObservedProject(project, dataDir, binary string) (string, error) {
	var err error
	project, err = filepath.Abs(project)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(project)
	if err != nil || !info.IsDir() {
		return "", errors.New("project directory not found")
	}
	dataDir, err = filepath.Abs(dataDir)
	if err != nil {
		return "", err
	}
	binary, err = filepath.Abs(binary)
	if err != nil {
		return "", err
	}
	settings := filepath.Join(project, ".claude", "settings.local.json")
	root := map[string]json.RawMessage{}
	if old, err := os.ReadFile(settings); err == nil {
		if json.Unmarshal(old, &root) != nil {
			return "", errors.New("existing Claude settings are not valid JSON")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	hooks := map[string][]json.RawMessage{}
	if old := root["hooks"]; len(old) > 0 {
		if json.Unmarshal(old, &hooks) != nil {
			return "", errors.New("existing Claude hooks are not valid JSON")
		}
	}
	for _, event := range []string{"SessionStart", "PostToolUse", "PostToolUseFailure", "SessionEnd"} {
		args := []string{"observe-hook", "--data", dataDir, "--project", project}
		handler := map[string]any{"type": "command", "command": binary, "args": args, "timeout": 10}
		group := map[string]any{"hooks": []any{handler}}
		already := false
		for _, raw := range hooks[event] {
			if strings.Contains(string(raw), `"observe-hook"`) && strings.Contains(string(raw), binary) && strings.Contains(string(raw), dataDir) {
				already = true
				break
			}
		}
		if !already {
			b, _ := json.Marshal(group)
			hooks[event] = append(hooks[event], b)
		}
	}
	root["hooks"], _ = json.Marshal(hooks)
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(settings), 0700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(settings), ".apg-settings-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return "", err
	}
	if _, err := tmp.Write(append(out, '\n')); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), settings); err != nil {
		return "", err
	}
	return settings, nil
}

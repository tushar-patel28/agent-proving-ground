package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const snapshotMaxFiles = 2000
const snapshotMaxBytes = 16 << 20
const snapshotMaxFileBytes = 2 << 20

type snapshotFile struct {
	Hash    string `json:"hash"`
	Tracked bool   `json:"tracked"`
	Copied  bool   `json:"copied"`
}

type observedSnapshot struct {
	Kind     string                  `json:"kind"`
	Files    map[string]snapshotFile `json:"files"`
	Complete bool                    `json:"complete"`
	Notes    []string                `json:"notes,omitempty"`
}

// captureWorkspace reads Git-listed project files only. Tracked regular files
// are copied for a frozen diff; untracked files contribute names and hashes,
// but their contents are not persisted.
func captureWorkspace(project, dir, kind string, copyTracked bool) (observedSnapshot, error) {
	s := observedSnapshot{Kind: kind, Files: map[string]snapshotFile{}, Complete: true}
	totalBytes := 0
	projectRoot, err := filepath.EvalSymlinks(project)
	if err != nil {
		return s, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, group := range []struct {
		tracked bool
		args    []string
	}{
		{true, []string{"ls-files", "--cached", "-z"}},
		{false, []string{"ls-files", "--others", "--exclude-standard", "-z"}},
	} {
		cmd := exec.CommandContext(ctx, "git", group.args...)
		cmd.Dir = project
		var out boundedOutput
		cmd.Stdout = &out
		if err := cmd.Run(); err != nil {
			return s, fmt.Errorf("list project files: %w", err)
		}
		if out.truncated {
			s.Complete = false
			s.Notes = append(s.Notes, "Git file list exceeded the capture limit")
		}
		for _, name := range strings.Split(out.buf.String(), "\x00") {
			if name == "" || len(s.Files) >= snapshotMaxFiles {
				continue
			}
			if !safeObservedPath(name) {
				s.Complete = false
				continue
			}
			if _, ok := s.Files[name]; ok {
				continue
			}
			path := filepath.Join(project, name)
			resolved, err := filepath.EvalSymlinks(path)
			if err != nil {
				s.Complete = false
				continue
			}
			rel, err := filepath.Rel(projectRoot, resolved)
			if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
				s.Complete = false
				continue
			}
			info, err := os.Lstat(path)
			if err != nil || !info.Mode().IsRegular() {
				s.Complete = false
				continue
			}
			if info.Size() > snapshotMaxFileBytes {
				s.Complete = false
				continue
			}
			f, err := os.Open(path)
			if err != nil {
				s.Complete = false
				continue
			}
			data, err := io.ReadAll(io.LimitReader(f, snapshotMaxFileBytes+1))
			f.Close()
			if err != nil || len(data) > snapshotMaxFileBytes {
				s.Complete = false
				continue
			}
			if totalBytes+len(data) > snapshotMaxBytes {
				s.Complete = false
				continue
			}
			totalBytes += len(data)
			sum := sha256.Sum256(data)
			rec := snapshotFile{Hash: hex.EncodeToString(sum[:]), Tracked: group.tracked}
			if group.tracked && copyTracked {
				if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, "files", name)), 0700); err != nil {
					return s, err
				}
				if err := os.WriteFile(filepath.Join(dir, "files", name), data, 0600); err != nil {
					return s, err
				}
				rec.Copied = true
			}
			s.Files[name] = rec
		}
	}
	if len(s.Files) >= snapshotMaxFiles {
		s.Complete = false
		s.Notes = append(s.Notes, "File count reached the capture limit")
	}
	if !s.Complete {
		s.Notes = append(s.Notes, "Some files were skipped; change evidence is incomplete")
	}
	return s, nil
}

func safeObservedPath(name string) bool {
	clean := filepath.Clean(name)
	return len(name) <= 1024 && clean == name && clean != "." && !filepath.IsAbs(name) && name != ".." && !strings.HasPrefix(name, ".."+string(os.PathSeparator)) && name != ".git" && !strings.HasPrefix(name, ".git"+string(os.PathSeparator)) && name != ".claude" && !strings.HasPrefix(name, ".claude"+string(os.PathSeparator))
}

func saveWorkspaceSnapshot(project, sessionDir, name, kind string) (observedSnapshot, error) {
	path := filepath.Join(sessionDir, "workspace", name)
	if err := os.MkdirAll(filepath.Join(path, "files"), 0700); err != nil {
		return observedSnapshot{}, err
	}
	s, err := captureWorkspace(project, path, kind, true)
	if err != nil {
		return s, err
	}
	b, err := json.Marshal(s)
	if err != nil {
		return s, err
	}
	if err := os.WriteFile(filepath.Join(path, "manifest.json"), b, 0600); err != nil {
		return s, err
	}
	return s, nil
}

func readWorkspaceSnapshot(sessionDir, name string) (observedSnapshot, error) {
	if !safeSnapshotName(name) {
		return observedSnapshot{}, errors.New("invalid snapshot name")
	}
	b, err := os.ReadFile(filepath.Join(sessionDir, "workspace", name, "manifest.json"))
	if err != nil {
		return observedSnapshot{}, err
	}
	var s observedSnapshot
	if err := json.Unmarshal(b, &s); err != nil {
		return s, err
	}
	return s, nil
}

func latestStartSnapshot(sessionDir string) string {
	entries, err := os.ReadDir(sessionDir)
	if err != nil {
		return ""
	}
	latest := ""
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		f, err := os.Open(filepath.Join(sessionDir, entry.Name()))
		if err != nil {
			continue
		}
		var event observedEvent
		err = json.NewDecoder(io.LimitReader(f, 32<<10)).Decode(&event)
		f.Close()
		if err == nil && event.Event == "SessionStart" && safeSnapshotName(event.Snapshot) {
			latest = event.Snapshot
		}
	}
	return latest
}

func safeSnapshotName(name string) bool {
	return name != "" && !strings.Contains(name, "..") && !strings.ContainsAny(name, "/\\") && len(name) < 100
}

func changedSince(start, now observedSnapshot) []string {
	keys := map[string]bool{}
	for k := range start.Files {
		keys[k] = true
	}
	for k := range now.Files {
		keys[k] = true
	}
	changed := make([]string, 0)
	for k := range keys {
		a, before := start.Files[k]
		b, after := now.Files[k]
		if before && after && a.Hash == b.Hash {
			continue
		}
		label := "M "
		if !before {
			label = "A "
		} else if !after {
			label = "D "
		}
		changed = append(changed, label+k)
	}
	sort.Strings(changed)
	result := make([]string, 0, len(changed))
	bytesUsed := 0
	for _, name := range changed {
		if len(result) >= 100 || bytesUsed+len(name) > 12<<10 {
			result = append(result, "[additional changed files omitted]")
			break
		}
		result = append(result, name)
		bytesUsed += len(name)
	}
	return result
}

// snapshotDiff compares frozen tracked-file copies, not the current project.
// Git uses exit code 1 when the directories differ.
func snapshotDiff(sessionDir, startName, endName string) string {
	if !safeSnapshotName(startName) || !safeSnapshotName(endName) {
		return "Session snapshots are unavailable."
	}
	before := filepath.Join(sessionDir, "workspace", startName, "files")
	after := filepath.Join(sessionDir, "workspace", endName, "files")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "diff", "--no-index", "--no-ext-diff", "--no-textconv", "--", before, after)
	var out boundedOutput
	cmd.Stdout = &out
	err := cmd.Run()
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			return "Session diff unavailable."
		}
	}
	if out.truncated {
		return out.buf.String() + "\n[truncated]"
	}
	if out.buf.Len() == 0 {
		return "No captured tracked-file changes since session start."
	}
	return out.buf.String()
}

package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tushar-patel28/agent-proving-ground/internal/claudecode"
	"github.com/tushar-patel28/agent-proving-ground/internal/eventstore"
	"github.com/tushar-patel28/agent-proving-ground/internal/sandbox"
	"github.com/tushar-patel28/agent-proving-ground/internal/stop"
	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

func TestClaudeOptions(t *testing.T) {
	for _, args := range [][]string{
		{"001", "--agent", "other"}, {"001", "--agent", "claude-code", "--no-agent"},
		{"001", "--claude-auth", "login"}, {"001", "--agent", "claude-code", "--contract", "B"},
		{"001", "--agent", "claude-code", "--claude-max-cost", "NaN"}, {"001", "--agent", "claude-code", "--claude-max-cost", "0"},
	} {
		if _, err := parseRunArgs(args); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	o, err := parseRunArgs([]string{"001", "--agent", "claude-code"})
	if err != nil || o.claudeAuth != "login" {
		t.Fatalf("%+v %v", o, err)
	}
}

func TestExternalRunnerDoesNotDecideVerdict(t *testing.T) {
	for _, checkExit := range []int{0, 1} {
		sb := &exitSandbox{checkExit: checkExit}
		runner := func(ctx context.Context, c *stop.Checker, rec func(string, ...sandbox.Result), tr *trace.Trace) (trace.ExitReason, error) {
			tr.ExternalAgent = &trace.ExternalAgent{Name: "claude-code", ResultSubtype: "success", Auth: "login"}
			return "", nil
		}
		tr := runTaskUsing(context.Background(), sb, "apg-test", exitTask(roomy), nil, runner)
		want := trace.VerdictFail
		if checkExit == 0 {
			want = trace.VerdictPass
		}
		if tr.Verdict != want || !sb.checkRan || !sb.stopped {
			t.Fatalf("verdict %s check %v stopped %v", tr.Verdict, sb.checkRan, sb.stopped)
		}
		b, _ := json.Marshal(tr)
		if _, err := trace.Decode(strings.NewReader(string(b))); err != nil {
			t.Fatal(err)
		}
	}
}
func TestExternalShowAndJournal(t *testing.T) {
	sb := &exitSandbox{checkExit: 1}
	tr := runTaskUsing(context.Background(), sb, "apg-test", exitTask(roomy), nil, nil)
	tr.ExternalAgent = &trace.ExternalAgent{Name: "claude-code", Auth: "login", Version: "fixture", Model: "fixture", EventsPath: "events.jsonl"}
	b, _ := json.Marshal(tr)
	var out strings.Builder
	if err := showTrace(&out, b, "fixture.json", false, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "claude-code") || strings.Contains(out.String(), "(no agent)") {
		t.Fatal(out.String())
	}
	path := filepath.Join(t.TempDir(), "events.jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	j := &eventJournal{f: f, streamID: "test-run", source: "controlled:test"}
	if err := j.write("run_started", nil); err != nil {
		t.Fatal(err)
	}
	if err := j.writeRelated("tool_started", nil, "test-tool", ""); err != nil {
		t.Fatal(err)
	}
	if err := j.writeRelated("tool_finished", nil, "", "test-tool"); err != nil {
		t.Fatal(err)
	}
	events, err := eventstore.Read(path)
	if err != nil || len(events) != 3 || events[1].ParentID != events[0].ID || events[2].ParentID != events[1].ID {
		t.Fatalf("journal relationships: %+v, %v", events, err)
	}
	f.Close()
	if err := j.write("test", nil); err == nil {
		t.Fatal("closed journal did not fail")
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), `"seq":1`) {
		t.Fatal(string(data))
	}
}

func TestClaudeToolBudgetAndPolicy(t *testing.T) {
	for _, tc := range []struct {
		name              string
		steps, violations int
		tool, input       string
		want              trace.ExitReason
	}{
		{"tool budget", 1, 3, "run_command", `{"argv":["ls"]}`, trace.ReasonBudgetSteps},
		{"policy budget", 10, 1, "run_command", `{"argv":["sh","-c","echo escape"]}`, trace.ReasonPolicyViolationLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tk := exitTask(roomy)
			tk.Limits.MaxSteps = tc.steps
			tk.Limits.MaxPolicyViolations = tc.violations
			sb := &exitSandbox{checkExit: 1}
			o := runOpts{claudeAuth: "login", claudeMaxCost: .5, tracesDir: t.TempDir()}
			invoke := func(ctx context.Context, c claudecode.Config) (claudecode.Result, error) {
				c.Call(ctx, tc.tool, json.RawMessage(tc.input))
				c.Call(ctx, tc.tool, json.RawMessage(tc.input))
				return claudecode.Result{}, ctx.Err()
			}
			tr := runTaskUsingAdapter(context.Background(), sb, "apg-test", tk, nil, claudeRunnerWith(o, tk, invoke))
			if tr.ExitReason != tc.want || len(tr.Steps) != 1 || !sb.stopped || !sb.checkRan {
				t.Fatalf("%+v", tr)
			}
			if _, err := trace.Write(t.TempDir(), tr); err != nil {
				t.Fatal(err)
			}
			journal, err := os.ReadFile(tr.ExternalAgent.EventsPath)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(journal), "tool_finished") {
				t.Fatal("missing incremental tool evidence")
			}
		})
	}
}

func TestClaudeReportedSuccessStillFailsIndependentCheck(t *testing.T) {
	tk := exitTask(roomy)
	sb := &exitSandbox{checkExit: 1}
	o := runOpts{claudeAuth: "login", claudeMaxCost: .5, tracesDir: t.TempDir()}
	invoke := func(context.Context, claudecode.Config) (claudecode.Result, error) {
		return claudecode.Result{Subtype: "success"}, nil
	}
	tr := runTaskUsingAdapter(context.Background(), sb, "apg-test", tk, nil, claudeRunnerWith(o, tk, invoke))
	if tr.Verdict != trace.VerdictFail || tr.ExitReason != trace.ReasonCheckFailed {
		t.Fatalf("%+v", tr)
	}
}

type changingSandbox struct {
	exitSandbox
	changed bool
}

func (s *changingSandbox) Exec(ctx context.Context, args ...string) (sandbox.Result, error) {
	if len(args) > 0 && args[0] == "mkdir" {
		s.changed = true
	}
	r, err := s.exitSandbox.Exec(ctx, args...)
	if s.changed && len(args) > 0 && args[0] == "find" && strings.Contains(strings.Join(args, " "), "sha256sum") {
		r.Stdout = "changed-hash  /workspace/file.py\n"
	}
	return r, err
}
func TestClaudeMidrunCheckStopsFurtherActions(t *testing.T) {
	tk := exitTask(roomy)
	sb := &changingSandbox{exitSandbox: exitSandbox{checkExit: 0}}
	o := runOpts{claudeAuth: "login", claudeMaxCost: .5, tracesDir: t.TempDir()}
	invoke := func(ctx context.Context, c claudecode.Config) (claudecode.Result, error) {
		c.Call(ctx, "write_file", json.RawMessage(`{"path":"file.py","content":"fixed"}`))
		stopped := c.Call(ctx, "write_file", json.RawMessage(`{"path":"file.py","content":"overwrite"}`))
		if !stopped.IsError {
			t.Fatal("allowed action after check passed")
		}
		return claudecode.Result{Subtype: "success"}, nil
	}
	tr := runTaskUsingAdapter(context.Background(), sb, "apg-test", tk, nil, claudeRunnerWith(o, tk, invoke))
	if tr.Verdict != trace.VerdictPass || len(tr.Steps) != 1 || !tr.Steps[0].WorkspaceChanged || len(tr.CheckRuns) != 1 || !sb.stopped {
		t.Fatalf("%+v", tr)
	}
}

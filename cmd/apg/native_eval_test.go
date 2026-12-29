package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tushar-patel28/agent-proving-ground/internal/gate"
	"github.com/tushar-patel28/agent-proving-ground/internal/sandbox"
	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

func TestNativeEvalAndCompare(t *testing.T) {
	root := t.TempDir()
	tasksDir := filepath.Join(root, "tasks")
	writeEvalTask(t, tasksDir, "006-repair", "PASS")
	writeEvalTask(t, tasksDir, "012-no-fix", "FAIL")
	if err := os.WriteFile(filepath.Join(tasksDir, "split.json"), []byte(`{"dev":[],"held_out":["006-repair","012-no-fix"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	tracesDir, resultsDir := filepath.Join(root, "traces"), filepath.Join(root, "results")
	ids := make([]string, 0, 2)
	for _, requested := range []string{"haiku", "sonnet"} {
		opts, err := parseEvalArgs([]string{"--set", "held-out", "--held-out-ok", "--agent", "claude-code", "--claude-model", requested,
			"--tasks", tasksDir, "--traces", tracesDir, "--out", filepath.Join(root, "out"), "--results", resultsDir})
		if err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		calls := 0
		env := evalEnv{
			newSandbox: func() (sandbox.Sandbox, string, error) { t.Fatal("native eval started kind"); return nil, "", nil },
			nativeRun: func(_ context.Context, o runOpts, tk task, g *gate.Config) *trace.Trace {
				if !g.Batch || o.claudeModel != requested || o.claudeMode != "native" {
					t.Errorf("native configuration: %+v gate %+v", o, g)
				}
				calls++
				now := time.Now().UTC()
				verdict, code, reason := trace.VerdictFail, 1, trace.ReasonCheckFailed
				if tk.Short == "006" && requested == "sonnet" {
					verdict, code, reason = trace.VerdictPass, 0, trace.ReasonCheckPassed
				}
				agentError, costReported, cost := "", true, 0.02
				if tk.Short == "006" && requested == "haiku" {
					agentError, costReported, cost = "API Error", false, 0
				}
				return &trace.Trace{
					SchemaVersion: trace.SchemaVersion, RunID: fmt.Sprintf("native-%s-%d", requested, calls),
					TaskID: tk.ID, Pod: "fixture", StartedAt: now, EndedAt: now,
					Commands: []trace.Command{}, Steps: []trace.Step{{N: 1, Tool: "Bash"}},
					ExitReason: reason, Verdict: verdict, Check: trace.Check{Ran: true, ExitCode: &code},
					CheckRuns: []trace.CheckRun{{Trigger: trace.TriggerFinal, ExitCode: code, Passed: code == 0}},
					ExternalAgent: &trace.ExternalAgent{Name: "claude-code", Mode: "native", Auth: "login",
						RequestedModel: requested, Model: "claude-" + requested + "-fixture",
						EstimatedCostUSD: cost, CostReported: costReported, Error: agentError},
				}
			},
			git: func() (string, bool) { return "abcdef123456", false }, now: time.Now,
			stdout: &stdout, stderr: &stderr,
		}
		exit := runEval(context.Background(), env, opts)
		if calls != 2 {
			t.Fatalf("%s: %d native calls, want 2", requested, calls)
		}
		if requested == "haiku" && exit != exitFail {
			t.Errorf("haiku exit %d, want unexpected fail", exit)
		}
		if requested == "sonnet" && exit != exitPass {
			t.Errorf("sonnet exit %d, want pass", exit)
		}
		if !strings.Contains(stdout.String(), "mode native") || !strings.Contains(stdout.String(), "Claude Code estimates") {
			t.Errorf("native report missing provenance:\n%s", stdout.String())
		}
	}
	entries, err := readLog(filepath.Join(resultsDir, "eval-log.jsonl"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("log: %d entries, %v", len(entries), err)
	}
	for _, e := range entries {
		ids = append(ids, e.EvalID)
		if e.Agent != "claude-code" || e.Mode != "native" || e.PromptContract != "" || e.PromptVersion != "" || len(e.Rows) != 2 {
			t.Errorf("native entry: %+v", e)
		}
	}
	if entries[0].Rows[0].Outcome != OutcomeError || entries[0].Summary.Errors != 1 {
		t.Errorf("CLI failure counted as a task result: %+v", entries[0])
	}
	if _, err := os.Stat(filepath.Join(resultsDir, "EVAL-LOG.md")); !os.IsNotExist(err) {
		t.Errorf("eval generated Markdown outside docs: %v", err)
	}
	var out, errOut bytes.Buffer
	if code := compareMain([]string{ids[0], ids[1], "--log", filepath.Join(resultsDir, "eval-log.jsonl"), "--traces", tracesDir}, &out, &errOut); code != exitPass {
		t.Fatalf("compare exit %d: %s", code, errOut.String())
	}
	for _, want := range []string{"mode", "native", "model differs", "mean tokens (input + output)", "n/a", "Claude Code costs are CLI estimates"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("comparison missing %q:\n%s", want, out.String())
		}
	}
}

func TestClaudeEvalArgs(t *testing.T) {
	for _, args := range [][]string{
		{"--set", "dev", "--agent", "claude-code", "--contract", "B"},
		{"--set", "dev", "--agent", "claude-code", "--claude-mode", "apg-tools", "--claude-permissions", "default"},
		{"--set", "dev", "--agent", "unknown"},
		{"--set", "dev", "--claude-model", "sonnet"},
	} {
		if _, err := parseEvalArgs(args); err == nil {
			t.Errorf("accepted invalid args %q", args)
		}
	}
}

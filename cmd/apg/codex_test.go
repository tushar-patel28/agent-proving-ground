package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tushar-patel28/agent-proving-ground/internal/codexcli"
	"github.com/tushar-patel28/agent-proving-ground/internal/eventstore"
	"github.com/tushar-patel28/agent-proving-ground/internal/gate"
	"github.com/tushar-patel28/agent-proving-ground/internal/sandbox"
	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

func TestCodexOptions(t *testing.T) {
	o, err := parseRunArgs([]string{"001", "--agent", "codex", "--codex-auth", "api-key", "--codex-model", "gpt-5"})
	if err != nil || o.agent != "codex" || o.codexAuth != "api-key" || o.codexModel != "gpt-5" {
		t.Fatalf("options: %+v %v", o, err)
	}
	for _, args := range [][]string{
		{"001", "--codex-model", "gpt-5"},
		{"001", "--agent", "codex", "--codex-auth", "other"},
		{"001", "--agent", "codex", "--claude-model", "sonnet"},
		{"001", "--agent", "codex", "--contract", "B"},
	} {
		if _, err := parseRunArgs(args); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
	e, err := parseEvalArgs([]string{"--set", "dev", "--agent", "codex", "--codex-auth", "api-key"})
	if err != nil || e.agent != "codex" || e.codexAuth != "api-key" {
		t.Fatalf("eval options: %+v %v", e, err)
	}
}

func TestCodexNativeLifecycleOnDocker(t *testing.T) {
	if testing.Short() {
		t.Skip("requires Docker images")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for _, image := range []string{codexcli.Image, codexcli.ProxyImage, "apg-sandbox:dev"} {
		if _, err := sandbox.ImageID(ctx, image); err != nil {
			t.Skip(err)
		}
	}
	t.Setenv("OPENAI_API_KEY", "sk-fixture-123456789012")
	tk, err := findTask(filepath.Join("..", "..", "tasks"), "001")
	if err != nil {
		t.Fatal(err)
	}
	o := runOpts{agent: "codex", codexAuth: "api-key", tracesDir: t.TempDir(), outDir: t.TempDir()}
	adapter := codexRunAdapter{opts: o, execute: func(ctx context.Context, d *sandbox.Docker, c codexcli.Config, observe func(codexcli.Observation) error) (codexcli.Result, error) {
		if c.Auth != "api-key" || !strings.Contains(c.Prompt, tk.Goal) {
			t.Fatalf("Codex config: %+v", c)
		}
		if err := c.Event(codexcli.Event{Type: "thread.started", ThreadID: "fixture-thread"}); err != nil {
			return codexcli.Result{}, err
		}
		if err := observe(codexcli.Observation{Kind: "tool_use", ID: "cmd-1", Name: "command_execution", Input: "repair"}); err != nil {
			return codexcli.Result{}, err
		}
		r, err := d.Exec(ctx, "python", "-c", `from pathlib import Path; p=Path('/workspace/calc/ops.py'); p.write_text(p.read_text().replace('a // b','a / b'))`)
		if err != nil || r.ExitCode != 0 {
			t.Fatalf("fake Codex edit: %v %s", err, r.Stderr)
		}
		if err := observe(codexcli.Observation{Kind: "tool_result", ID: "cmd-1", Name: "command_execution", Output: "done"}); err != nil {
			return codexcli.Result{}, err
		}
		if err := observe(codexcli.Observation{Kind: "tool_result", ID: "change-1", Name: "file_change", Input: "update:calc/ops.py"}); err != nil {
			return codexcli.Result{}, err
		}
		return codexcli.Result{Version: "fixture", SessionID: "fixture-thread", Subtype: "success", Turns: 1, InputTokens: 80, OutputTokens: 20, TokensReported: true}, nil
	}}
	tr := executeAdapter(ctx, adapter, tk, &gate.Config{In: strings.NewReader(""), Out: io.Discard, OutDir: o.outDir})
	if tr.Verdict != trace.VerdictPass || !tr.Check.Ran || tr.ExternalAgent.Name != "codex" || len(tr.Steps) != 2 || !tr.ExternalAgent.TokensReported || tr.ExternalAgent.CostReported {
		t.Fatalf("Codex trace: verdict %s error %s agent %+v steps %+v", tr.Verdict, tr.Error, tr.ExternalAgent, tr.Steps)
	}
	events, err := eventstore.Read(tr.EventsPath)
	if err != nil || len(events) < 7 {
		t.Fatalf("journal: %d %v", len(events), err)
	}
	if events[0].Source != "controlled:codex:native" {
		t.Fatal(events[0].Source)
	}
	if records, err := listEvaluationRecords(o.outDir, tr.RunID); err != nil || len(records) != 1 || records[0].Verdict != trace.VerdictPass {
		t.Fatalf("evaluation: %+v %v", records, err)
	}
}

func TestCodexEvalComparedWithClaude(t *testing.T) {
	root := t.TempDir()
	tasksDir := filepath.Join(root, "tasks")
	writeEvalTask(t, tasksDir, "001-repair", "PASS")
	if err := os.WriteFile(filepath.Join(tasksDir, "split.json"), []byte(`{"dev":["001-repair"],"held_out":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	tracesDir, resultsDir := filepath.Join(root, "traces"), filepath.Join(root, "results")
	for _, agent := range []string{"claude-code", "codex"} {
		opts, err := parseEvalArgs([]string{"--set", "dev", "--agent", agent, "--tasks", tasksDir, "--traces", tracesDir, "--out", filepath.Join(root, "out"), "--results", resultsDir})
		if err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		env := evalEnv{newSandbox: func() (sandbox.Sandbox, string, error) {
			t.Fatal("native agent used prepared sandbox")
			return nil, "", nil
		},
			nativeRun: func(_ context.Context, o runOpts, tk task, g *gate.Config) *trace.Trace {
				if o.agent != agent || !g.Batch {
					t.Fatalf("run options %+v", o)
				}
				now := time.Now().UTC()
				code := 0
				a := &trace.ExternalAgent{Name: agent, Mode: "native", Auth: "login", RequestedModel: o.codexModel, TokensReported: agent == "codex", InputTokens: 50, OutputTokens: 10, CostReported: agent == "claude-code", EstimatedCostUSD: .01}
				if agent == "claude-code" {
					a.RequestedModel = o.claudeModel
				}
				return &trace.Trace{SchemaVersion: trace.SchemaVersion, RunID: agent + "-run", TaskID: tk.ID, Pod: "fixture", StartedAt: now, EndedAt: now, Verdict: trace.VerdictPass, ExitReason: trace.ReasonCheckPassed, Check: trace.Check{Ran: true, ExitCode: &code}, ExternalAgent: a, Steps: []trace.Step{{N: 1, Tool: "command_execution"}}}
			}, git: func() (string, bool) { return "abc123456789", false }, now: time.Now, stdout: &stdout, stderr: &stderr}
		if exit := runEval(context.Background(), env, opts); exit != exitPass {
			t.Fatalf("%s eval exit %d: %s", agent, exit, stderr.String())
		}
		if agent == "codex" && (!strings.Contains(stdout.String(), "Codex CLI does not report a cost estimate") || !strings.Contains(stdout.String(), "n/a")) {
			t.Fatalf("Codex report: %s", stdout.String())
		}
	}
	entries, err := readLog(filepath.Join(resultsDir, "eval-log.jsonl"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("eval log: %+v %v", entries, err)
	}
	var out, errOut bytes.Buffer
	if code := compareMain([]string{entries[0].EvalID, entries[1].EvalID, "--log", filepath.Join(resultsDir, "eval-log.jsonl"), "--traces", tracesDir}, &out, &errOut); code != exitPass {
		t.Fatalf("cross-agent compare %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "agent differs") || !strings.Contains(out.String(), "Codex tokens come from its CLI report") || !strings.Contains(out.String(), "APG task prompt (per-task hash in each trace)") {
		t.Fatalf("comparison omitted evidence limits: %s", out.String())
	}
}

package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tushar-patel28/agent-proving-ground/internal/claudecode"
	"github.com/tushar-patel28/agent-proving-ground/internal/codexcli"
	"github.com/tushar-patel28/agent-proving-ground/internal/gate"
	"github.com/tushar-patel28/agent-proving-ground/internal/sandbox"
	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

func nativeMain(ctx context.Context, o runOpts, tk task, stdout, stderr io.Writer) int {
	g := &gate.Config{In: os.Stdin, Out: stderr, Interactive: isTerminal(os.Stdin), OutDir: o.outDir}
	var tr *trace.Trace
	if o.agent == "codex" {
		tr = runCodexTask(ctx, o, tk, g)
	} else {
		tr = runNativeTask(ctx, o, tk, g)
	}
	p, err := trace.Write(o.tracesDir, tr)
	if err != nil {
		fmt.Fprintf(stderr, "apg run: write native trace: %v\n", err)
		return exitError
	}
	decision := "none"
	if tr.Gate != nil {
		decision = tr.Gate.Decision
	}
	fmt.Fprintf(stdout, "%s  %s  native_items=%d  reason=%s  gate=%s  trace=%s\n", tk.Short, tr.Verdict, len(tr.Steps), tr.ExitReason, decision, p)
	if tr.Error != "" {
		fmt.Fprintln(stderr, "apg run:", tr.Error)
	}
	if len(tr.ExternalAgent.CleanupErrors) > 0 {
		for _, err := range tr.ExternalAgent.CleanupErrors {
			fmt.Fprintln(stderr, "apg cleanup:", err)
		}
		return exitError
	}
	if tr.ExitReason == trace.ReasonError {
		return exitError
	}
	if tr.Verdict == trace.VerdictPass {
		return exitPass
	}
	return exitFail
}

// runNativeTask has an intentionally separate lifecycle: never run the old
// mid-step checker against Claude Code's live processes or working directory.
func runNativeTask(ctx context.Context, o runOpts, tk task, g *gate.Config) *trace.Trace {
	return runNativeTaskWith(ctx, o, tk, g, claudecode.NativeRun)
}

type nativeExecutor func(context.Context, *sandbox.Docker, claudecode.Config, string, func(claudecode.Observation) error) (claudecode.Result, error)

type nativeRunAdapter struct {
	opts    runOpts
	execute nativeExecutor
	imageID func(context.Context, string) (string, error)
}

func (a nativeRunAdapter) Configuration() agentConfiguration {
	return agentConfiguration{Name: "claude-code", Mode: "native", Model: a.opts.claudeModel, Authentication: a.opts.claudeAuth, PermissionMode: a.opts.claudePermissions, MaxCostUSD: a.opts.claudeMaxCost}
}
func (a nativeRunAdapter) Capabilities() agentCapabilities {
	return agentCapabilities{ToolEvents: true, WorkspaceChanges: true, FinalArtifacts: true, Cancellation: true}
}
func (a nativeRunAdapter) JournalDir() string                        { return a.opts.tracesDir }
func (a nativeRunAdapter) Artifacts(tr *trace.Trace) []agentArtifact { return gateArtifacts(tr) }
func (a nativeRunAdapter) Run(ctx context.Context, tk task, g *gate.Config) *trace.Trace {
	return runNativeLifecycle(ctx, a, nativeExecution{opts: a.opts, claudeExecute: a.execute, imageID: a.imageID}, tk, g)
}

var _ agentAdapter = nativeRunAdapter{}

func runNativeTaskWith(ctx context.Context, o runOpts, tk task, g *gate.Config, execute nativeExecutor) *trace.Trace {
	return executeAdapter(ctx, nativeRunAdapter{opts: o, execute: execute}, tk, g)
}

func runCodexTask(ctx context.Context, o runOpts, tk task, g *gate.Config) *trace.Trace {
	return executeAdapter(ctx, codexRunAdapter{opts: o, execute: codexcli.Run}, tk, g)
}

type codexExecutor func(context.Context, *sandbox.Docker, codexcli.Config, func(codexcli.Observation) error) (codexcli.Result, error)

type codexRunAdapter struct {
	opts    runOpts
	execute codexExecutor
	imageID func(context.Context, string) (string, error)
}

func (a codexRunAdapter) Configuration() agentConfiguration {
	return agentConfiguration{Name: "codex", Mode: "native", Model: a.opts.codexModel, Authentication: a.opts.codexAuth, PermissionMode: "container-isolated"}
}
func (a codexRunAdapter) Capabilities() agentCapabilities {
	return agentCapabilities{ToolEvents: true, AgentMessages: true, WorkspaceChanges: true, FinalArtifacts: true, Cancellation: true}
}
func (a codexRunAdapter) JournalDir() string                        { return a.opts.tracesDir }
func (a codexRunAdapter) Artifacts(tr *trace.Trace) []agentArtifact { return gateArtifacts(tr) }
func (a codexRunAdapter) Run(ctx context.Context, tk task, g *gate.Config) *trace.Trace {
	return runNativeLifecycle(ctx, a, nativeExecution{opts: a.opts, codexExecute: a.execute, imageID: a.imageID}, tk, g)
}

var _ agentAdapter = codexRunAdapter{}

type nativeExecution struct {
	opts          runOpts
	claudeExecute nativeExecutor
	codexExecute  codexExecutor
	imageID       func(context.Context, string) (string, error)
}

func runNativeLifecycle(ctx context.Context, adapter agentAdapter, spec nativeExecution, tk task, g *gate.Config) *trace.Trace {
	o, execute := spec.opts, spec.claudeExecute
	isCodex := o.agent == "codex"
	imageID := spec.imageID
	if imageID == nil {
		imageID = sandbox.ImageID
	}
	now := time.Now().UTC()
	suffix := make([]byte, 8)
	_, randomErr := rand.Read(suffix)
	id := trace.NewRunID(now, hex.EncodeToString(suffix))
	if o.webStarted != nil {
		o.webStarted(id)
	}
	agentImage, proxyImage := claudecode.NativeImage, claudecode.ProxyImage
	if isCodex {
		agentImage, proxyImage = codexcli.Image, codexcli.ProxyImage
	}
	agent := &sandbox.Docker{Name: "apg-native-" + hex.EncodeToString(suffix), Image: agentImage, Native: true}
	evaluator := &sandbox.Docker{Name: agent.Name + "-eval", Image: "apg-sandbox:dev"}
	egress := sandbox.Egress{Name: agent.Name + "-net", Image: proxyImage}
	agent.Network = egress.Name
	a := &trace.ExternalAgent{Name: "claude-code", Mode: "native", Auth: o.claudeAuth, RequestedModel: o.claudeModel, MaxTurns: tk.Limits.MaxSteps, MaxCostUSD: o.claudeMaxCost,
		PermissionMode: o.claudePermissions, Network: "model-only HTTPS proxy; direct egress disabled", Evaluator: evaluator.Name,
		LimitNotes: []string{"Native tools run without APG's command allowlist or mid-run checks", "max_steps bounds Claude Code turns, not native tool calls", "Claude Code's cost cap is an estimate and can overshoot; no token cap is enforced", "Native login credentials are accessible to code inside the agent container; the evaluator receives no credentials", "Snapshot supports regular files and directories only, up to 128 MiB and 20000 entries"}}
	if isCodex {
		a.Name, a.Auth, a.RequestedModel = "codex", o.codexAuth, o.codexModel
		a.PermissionMode, a.MaxTurns, a.MaxCostUSD = "container-isolated", 0, 0
		a.Network = "OpenAI HTTPS proxy; direct egress disabled"
		a.LimitNotes = []string{"Codex uses its native tools inside the agent container", "APG enforces task timeout but Codex CLI does not enforce max_steps, max_total_tokens or max_cost_usd", "Codex JSONL reports item events and token usage but no cost estimate or authoritative model ID", "File-change events list paths; APG derives the patch from the frozen workspace", "Login credentials are accessible to code inside the agent container; the evaluator receives none"}
	}
	tr := &trace.Trace{SchemaVersion: trace.SchemaVersion, RunID: id, TaskID: tk.ID, Pod: agent.Name, StartedAt: now, ExternalAgent: a, ExitReason: trace.ReasonError, Verdict: trace.VerdictFail}
	defer func() { tr.EndedAt = time.Now().UTC() }()
	fail := func(err error) *trace.Trace {
		tr.Error = err.Error()
		tr.ExitReason = trace.ReasonError
		tr.Verdict = trace.VerdictFail
		tr.Check = trace.Check{}
		return tr
	}
	if randomErr != nil {
		return fail(randomErr)
	}
	j, f, err := beginAgentJournal(adapter.JournalDir(), tr, tk, adapter)
	if err != nil {
		return fail(fmt.Errorf("event journal: %w", err))
	}
	a.EventsPath = tr.EventsPath
	defer f.Close()
	defer func() {
		if err := j.write("run_finished", map[string]any{"verdict": tr.Verdict, "exit_reason": tr.ExitReason, "error": tr.Error, "cleanup_errors": a.CleanupErrors, "gate": tr.Gate, "artifacts": adapter.Artifacts(tr)}); err != nil {
			if tr.Error != "" {
				tr.Error += "; "
			}
			tr.Error += "event journal completion failed: " + err.Error()
			tr.ExitReason = trace.ReasonError
			tr.Verdict = trace.VerdictFail
			tr.Check = trace.Check{}
		}
	}()
	prepCtx, prepCancel := context.WithTimeout(ctx, setupTimeout)
	defer prepCancel()
	a.AgentImage, err = imageID(prepCtx, agent.Image)
	if err != nil {
		return fail(err)
	}
	a.EvaluatorImage, err = imageID(prepCtx, evaluator.Image)
	if err != nil {
		return fail(err)
	}
	a.ProxyImage, err = imageID(prepCtx, egress.Image)
	if err != nil {
		return fail(err)
	}
	// Run exactly the inspected content-addressed images, even if tags move.
	agent.Image = a.AgentImage
	agent.ExportImage = a.EvaluatorImage
	evaluator.Image = a.EvaluatorImage
	egress.Image = a.ProxyImage
	if isCodex {
		if o.codexAuth == "login" {
			if _, err := sandbox.DockerCommand(prepCtx, "volume", "inspect", codexcli.LoginVolume); err != nil {
				return fail(errors.New("container Codex login is not configured; run apg codex-login in a terminal"))
			}
			agent.LoginVolume = codexcli.LoginVolume
		} else if os.Getenv("OPENAI_API_KEY") == "" {
			return fail(errors.New("--codex-auth api-key requires OPENAI_API_KEY"))
		}
	} else if o.claudeAuth == "login" {
		if _, err := sandbox.DockerCommand(prepCtx, "volume", "inspect", claudecode.LoginVolume); err != nil {
			return fail(errors.New("container login is not configured; run ./bin/apg claude-login in your terminal"))
		}
		agent.LoginVolume = claudecode.LoginVolume
	} else if os.Getenv("ANTHROPIC_API_KEY") == "" {
		return fail(errors.New("--claude-auth api-key requires ANTHROPIC_API_KEY"))
	}
	record := func(phase string, results ...sandbox.Result) {
		for _, r := range results {
			tr.Commands = append(tr.Commands, trace.Command{Phase: phase, Actor: trace.ActorFor(phase), Result: r})
		}
	}
	// Defers remove the whole container, including native background processes,
	// even after cancellation or an evaluator failure. The login volume persists.
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		for _, d := range []*sandbox.Docker{agent, evaluator} {
			r, err := d.Stop(cleanup)
			record(trace.PhaseStop, r)
			if err != nil && !strings.Contains(r.Stderr, "No such container") {
				a.CleanupErrors = append(a.CleanupErrors, err.Error())
			}
		}
		if err := egress.Stop(cleanup); err != nil {
			a.CleanupErrors = append(a.CleanupErrors, err.Error())
		}
	}()
	if err = egress.Start(prepCtx); err != nil {
		return fail(err)
	}
	rs, err := agent.Start(prepCtx)
	record(trace.PhaseStart, rs...)
	if err != nil {
		return fail(err)
	}
	// Verify proxy readiness before auth/model requests. No model is called here.
	if err = waitNativeProxy(prepCtx, agent); err != nil {
		return fail(err)
	}
	if isCodex && o.codexAuth == "login" {
		loginResult, loginErr := agent.Exec(prepCtx, "sh", "-c", `mkdir -p "$CODEX_HOME" && cp /login/auth.json "$CODEX_HOME/auth.json" && chmod 600 "$CODEX_HOME/auth.json"`)
		if loginErr != nil || loginResult.ExitCode != 0 {
			return fail(errors.New("cannot initialize Codex container login; run apg codex-login"))
		}
	} else if !isCodex && o.claudeAuth == "login" {
		if err = claudecode.PrepareNativeLogin(prepCtx, agent); err != nil {
			return fail(err)
		}
	}
	r, err := agent.CopyIn(prepCtx, tk.Repo+string(filepath.Separator)+".", "/workspace")
	record(trace.PhaseSetup, r)
	if err != nil {
		return fail(err)
	}
	// A local git repository enables native status/diff tools without a remote.
	r, err = agent.Exec(prepCtx, "sh", "-c", "git init -q && git add . && git -c user.name=APG -c user.email=apg@localhost commit -qm baseline")
	record(trace.PhaseSetup, r)
	if err != nil || r.ExitCode != 0 {
		return fail(errors.New("cannot initialize native task repository"))
	}
	prompt := "Task: " + tk.Goal + "\n\nWork in /workspace. Complete the task using your normal tools. Report what you changed and verified when finished."
	cfg := claudecode.Config{Auth: o.claudeAuth, Model: o.claudeModel, MaxTurns: tk.Limits.MaxSteps, MaxCostUSD: o.claudeMaxCost, Prompt: prompt}
	promptHash := sha256.Sum256([]byte(prompt))
	a.TaskPromptSHA256 = hex.EncodeToString(promptHash[:])
	cfg.Event = func(e claudecode.Event) error { return j.write("agent_event", e) }
	toolSteps := map[string]int{}
	observe := func(obs claudecode.Observation) error {
		if obs.Kind == "tool_use" {
			toolSteps[obs.ID] = len(tr.Steps)
			tr.Steps = append(tr.Steps, trace.Step{N: len(tr.Steps) + 1, Tool: obs.Name, Input: obs.Input, StopReason: "native_tool_use"})
		} else if idx, ok := toolSteps[obs.ID]; ok {
			tr.Steps[idx].Output = obs.Output
			tr.Steps[idx].IsError = obs.IsError
		} else if obs.Kind == "tool_result" {
			toolSteps[obs.ID] = len(tr.Steps)
			tr.Steps = append(tr.Steps, trace.Step{N: len(tr.Steps) + 1, Tool: obs.Name, Input: obs.Input, Output: obs.Output, IsError: obs.IsError, StopReason: "native_tool_use"})
			if err := j.writeRelated("native_tool", claudecode.Observation{Kind: "tool_use", ID: obs.ID, Name: obs.Name, Input: obs.Input}, obs.ID, ""); err != nil {
				return err
			}
		}
		if obs.Kind == "tool_use" {
			return j.writeRelated("native_tool", obs, obs.ID, obs.ParentID)
		}
		if obs.Kind == "tool_result" {
			return j.writeRelated("native_tool", obs, "", obs.ID)
		}
		return j.write("native_tool", obs)
	}
	agentCtx, agentCancel := context.WithTimeout(ctx, tk.Limits.Timeout)
	var result claudecode.Result
	var agentErr error
	if isCodex {
		codexExecute := spec.codexExecute
		if codexExecute == nil {
			codexExecute = codexcli.Run
		}
		cr, err := codexExecute(agentCtx, agent, codexcli.Config{Auth: o.codexAuth, Model: o.codexModel, Prompt: prompt,
			Event: func(e codexcli.Event) error { return j.write("agent_event", e) }}, func(obs codexcli.Observation) error {
			return observe(claudecode.Observation{Kind: obs.Kind, ID: obs.ID, Name: obs.Name, Input: obs.Input, Output: obs.Output, IsError: obs.IsError})
		})
		result.Version, result.SessionID, result.Subtype, result.Turns = cr.Version, cr.SessionID, cr.Subtype, cr.Turns
		a.InputTokens, a.OutputTokens, a.TokensReported = cr.InputTokens, cr.OutputTokens, cr.TokensReported
		agentErr = err
	} else {
		result, agentErr = execute(agentCtx, agent, cfg, o.claudePermissions, observe)
	}
	timedOut := errors.Is(agentCtx.Err(), context.DeadlineExceeded)
	agentCancel()
	a.Version, a.Model, a.SessionID = result.Version, result.Model, result.SessionID
	a.ResultSubtype, a.Turns, a.EstimatedCostUSD, a.CostReported = result.Subtype, result.Turns, result.CostUSD, result.CostReported
	if agentErr != nil {
		a.Error = agentErr.Error()
	}
	if err = j.write("agent_finished", a); err != nil {
		return fail(err)
	}
	if ctx.Err() != nil {
		return fail(ctx.Err())
	}
	// On timeout freeze the still-running container before collecting files.
	// No agent process is allowed to mutate the exported snapshot.
	finishCtx, finishCancel := context.WithTimeout(ctx, setupTimeout)
	defer finishCancel()
	r, err = agent.Pause(finishCtx)
	record(trace.PhaseGate, r)
	if err != nil {
		return fail(err)
	}
	runDir := filepath.Join(o.outDir, id)
	if err = os.MkdirAll(runDir, 0o700); err != nil {
		return fail(err)
	}
	snapshotTmp, err := os.MkdirTemp(runDir, ".snapshot-*")
	if err != nil {
		return fail(err)
	}
	defer os.RemoveAll(snapshotTmp)
	if err = agent.Snapshot(finishCtx, snapshotTmp); err != nil {
		return fail(fmt.Errorf("snapshot: %w", err))
	}
	snapshot := filepath.Join(runDir, "snapshot")
	if _, err = os.Lstat(snapshot); err == nil {
		return fail(errors.New("snapshot destination already exists"))
	} else if !errors.Is(err, os.ErrNotExist) {
		return fail(err)
	}
	if err = os.Rename(snapshotTmp, snapshot); err != nil {
		return fail(err)
	}
	manifest, err := newEvaluationManifest(tk, filepath.Dir(tk.Dir), snapshot, id)
	if err != nil {
		return fail(err)
	}
	if err = writeExclusiveJSON(filepath.Join(runDir, "evaluation-manifest.json"), manifest); err != nil {
		return fail(err)
	}
	r, err = agent.Stop(finishCtx)
	record(trace.PhaseStop, r)
	if err != nil {
		return fail(err)
	}
	// Compute the artifact before any evaluator can execute submitted code.
	diff, err := gate.Diff(tk.Repo, snapshot)
	if err != nil {
		return fail(err)
	}
	checkBytes, err := os.ReadFile(tk.Check)
	if err != nil {
		return fail(err)
	}
	checkFile, err := os.CreateTemp(runDir, ".original-check-*.sh")
	if err != nil {
		return fail(err)
	}
	defer os.Remove(checkFile.Name())
	if _, err = checkFile.Write(checkBytes); err != nil {
		checkFile.Close()
		return fail(err)
	}
	if err = checkFile.Close(); err != nil {
		return fail(err)
	}
	outcome, err := evaluateSnapshot(finishCtx, evaluator, snapshot, checkFile.Name(), record)
	tr.CheckRuns = outcome.Runs
	if err != nil {
		return fail(err)
	}
	tr.Check = outcome.Check
	code := *outcome.Check.ExitCode
	tr.ExitReason = trace.ReasonCheckFailed
	tr.Verdict = outcome.Verdict
	if outcome.Verdict == trace.VerdictPass {
		tr.ExitReason = trace.ReasonCheckPassed
	}
	if timedOut {
		tr.ExitReason = trace.ReasonTimeout
	} else if result.Subtype == "error_max_turns" {
		tr.ExitReason = trace.ReasonBudgetSteps
	} else if result.Subtype == "error_max_budget_usd" {
		tr.ExitReason = trace.ReasonBudgetCost
	}
	// An agent error is recorded separately: evaluation is about the final files,
	// and cannot be replaced by either a CLI success or a CLI failure claim.
	evalRecord, err := newEvaluationRecord(manifest, checkBytes, a.EvaluatorImage, true, tr.Check, tr.CheckRuns, tr.Verdict, nil)
	if err != nil {
		return fail(err)
	}
	if err = saveEvaluationRecord(o.outDir, evalRecord, checkBytes); err != nil {
		return fail(err)
	}
	if err = j.write("evaluation_finished", map[string]any{"container": evaluator.Name, "check": tr.Check, "verdict": tr.Verdict, "evaluation_id": evalRecord.ID, "task_version": manifest.TaskVersion, "evaluator_version": evalRecord.EvaluatorVersion}); err != nil {
		return fail(err)
	}
	if g != nil {
		summary := gate.Summary{CheckRan: true, CheckExit: &code, Verdict: tr.Verdict, ExitReason: tr.ExitReason}
		decision := gate.Run(ctx, *g, id, summary, func(context.Context) ([]byte, error) { return diff, nil })
		tr.Gate = &decision
	}
	return tr
}

func waitNativeProxy(ctx context.Context, d *sandbox.Docker) error {
	for attempt := 0; attempt < 15; attempt++ {
		r, err := d.Exec(ctx, "python", "-c", `import socket; socket.create_connection(("apg-proxy",3128),timeout=1).close()`)
		if err == nil && r.ExitCode == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	return errors.New("native egress proxy did not become ready")
}

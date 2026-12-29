package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"strings"
	"sync"

	"github.com/tushar-patel28/agent-proving-ground/internal/claudecode"
	"github.com/tushar-patel28/agent-proving-ground/internal/eventstore"
	"github.com/tushar-patel28/agent-proving-ground/internal/loop"
	"github.com/tushar-patel28/agent-proving-ground/internal/sandbox"
	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

func validateAgentOptions(o runOpts, fs *flag.FlagSet) error {
	if o.agent != "builtin" && o.agent != "claude-code" && o.agent != "codex" {
		return fmt.Errorf("unknown agent %q", o.agent)
	}
	if o.agent == "codex" {
		if o.noAgent {
			return errors.New("--agent codex cannot be combined with --no-agent")
		}
		if o.codexAuth != "login" && o.codexAuth != "api-key" {
			return errors.New("--codex-auth must be login or api-key")
		}
	}
	if o.agent == "claude-code" {
		if o.claudeMode != "native" && o.claudeMode != "apg-tools" {
			return errors.New("--claude-mode must be native or apg-tools")
		}
		switch o.claudePermissions {
		case "bypassPermissions", "acceptEdits", "default", "auto":
		default:
			return errors.New("invalid --claude-permissions")
		}
		if o.noAgent {
			return errors.New("--agent claude-code cannot be combined with --no-agent")
		}
		if o.claudeAuth != "login" && o.claudeAuth != "api-key" {
			return errors.New("--claude-auth must be login or api-key")
		}
		if o.claudeMaxCost <= 0 || math.IsNaN(o.claudeMaxCost) || math.IsInf(o.claudeMaxCost, 0) {
			return errors.New("--claude-max-cost must be positive and finite")
		}
	}
	var err error
	fs.Visit(func(f *flag.Flag) {
		if o.agent == "codex" && f.Name == "contract" {
			err = errors.New("--contract applies to the builtin agent")
		}
		if o.agent != "codex" && strings.HasPrefix(f.Name, "codex-") {
			err = errors.New("--codex-* options require --agent codex")
		}
		if f.Name == "claude-permissions" && o.claudeMode != "native" {
			err = errors.New("--claude-permissions applies only to native mode")
		}
		if o.agent == "claude-code" && f.Name == "contract" {
			err = errors.New("--contract applies to the builtin agent; Claude Code uses its own system prompt")
		}
		if o.agent != "claude-code" && strings.HasPrefix(f.Name, "claude-") {
			err = errors.New("--claude-* options require --agent claude-code")
		}
	})
	return err
}
func claudeConfig(o runOpts, tk task) claudecode.Config {
	return claudecode.Config{Auth: o.claudeAuth, Model: o.claudeModel, MaxTurns: tk.Limits.MaxSteps, MaxCostUSD: o.claudeMaxCost,
		Prompt: fmt.Sprintf("Task: %s\nYour files are in /workspace, accessible only through apg MCP tools. APG runs independent checks after changes. You have at most %d tool calls. Inspect the implementation and fix the task; do not change existing tests.", tk.Goal, tk.Limits.MaxSteps)}
}

// A journal survives interruption before the final trace is written. Every
// record is flushed to disk; only selected CLI metadata and APG tool/check data
// are retained. It is intentionally not a copy of Claude Code's raw stream.
type eventJournal struct {
	mu       sync.Mutex
	f        *os.File
	seq      int
	err      error
	streamID string
	source   string
	rootID   string
}

func (j *eventJournal) write(kind string, data any) error {
	return j.writeRelated(kind, data, "", "")
}

func (j *eventJournal) writeRelated(kind string, data any, id, parentID string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.err != nil {
		return j.err
	}
	streamID := j.streamID
	if streamID == "" {
		streamID = "legacy"
	}
	source := j.source
	if source == "" {
		source = "controlled"
	}
	event, err := eventstore.New(streamID, source, kind, data)
	if err != nil {
		j.err = err
		return err
	}
	if id != "" {
		event.ID = id
	}
	if kind == "run_started" {
		j.rootID = event.ID
	} else if parentID != "" {
		event.ParentID = parentID
	} else {
		event.ParentID = j.rootID
	}
	j.seq++
	event.Seq = j.seq
	j.err = eventstore.Append(j.f, event)
	return j.err
}

type claudeToolAdapter struct {
	opts runOpts
	task task
	run  func(context.Context, claudecode.Config) (claudecode.Result, error)
}

func (a claudeToolAdapter) Configuration() agentConfiguration {
	return agentConfiguration{Name: "claude-code", Mode: "apg-tools", Model: a.opts.claudeModel, Authentication: a.opts.claudeAuth, MaxCostUSD: a.opts.claudeMaxCost}
}
func (a claudeToolAdapter) Capabilities() agentCapabilities {
	return agentCapabilities{ToolEvents: true, WorkspaceChanges: true, FinalArtifacts: true, Cancellation: true}
}
func (a claudeToolAdapter) JournalDir() string                        { return a.opts.tracesDir }
func (a claudeToolAdapter) Artifacts(tr *trace.Trace) []agentArtifact { return gateArtifacts(tr) }

func claudeRunner(o runOpts, tk task) agentPhase {
	return claudeRunnerWith(o, tk, claudecode.Run)
}

func claudeRunnerWith(o runOpts, tk task, run func(context.Context, claudecode.Config) (claudecode.Result, error)) agentPhase {
	return claudeToolAdapter{opts: o, task: tk, run: run}
}

func (a claudeToolAdapter) Execute(ctx context.Context, env agentEnvironment) (trace.ExitReason, error) {
	o, tk, sb, checker, tr, j := a.opts, a.task, env.Sandbox, env.Checker, env.Trace, env.Events
	if j == nil {
		return "", errors.New("Claude Code event journal unavailable")
	}
	cfg := claudeConfig(o, tk)
	tr.ExternalAgent = &trace.ExternalAgent{Name: "claude-code", Mode: "apg-tools", Auth: cfg.Auth, RequestedModel: cfg.Model, MaxCostUSD: cfg.MaxCostUSD, MaxTurns: cfg.MaxTurns, MaxToolCalls: tk.Limits.MaxSteps,
		LimitNotes: []string{"max_steps bounds APG tool calls and separately Claude Code turns", "Claude Code enforces an estimated cost cap after responses; it may overshoot and is not a billing guarantee", "the builtin token limit and per-reply token limit are not enforced by this adapter", "task execution is isolated; the Claude Code host process and organization-managed configuration are trusted"}}
	tr.ExternalAgent.EventsPath = tr.EventsPath
	agentCtx, cancel := context.WithTimeout(ctx, tk.Limits.Timeout)
	defer cancel()
	defs, err := loop.ExternalTools(tk.AllowedTools)
	if err != nil {
		return "", err
	}
	for _, d := range defs {
		cfg.Tools = append(cfg.Tools, claudecode.Tool{Name: d.Name, Description: d.Description, InputSchema: d.InputSchema})
	}
	var reason trace.ExitReason
	var callErr error
	denied := 0
	cfg.Call = func(callCtx context.Context, name string, input json.RawMessage) claudecode.ToolResult {
		if reason != "" {
			return claudecode.Reply("APG has stopped task actions: "+string(reason)+". Finish your response.", true)
		}
		if len(tr.Steps) >= tk.Limits.MaxSteps {
			reason = trace.ReasonBudgetSteps
			cancel()
			return claudecode.Reply("APG tool-call budget exhausted", true)
		}
		n := len(tr.Steps) + 1
		toolEventID := fmt.Sprintf("%s-tool-%d", tr.RunID, n)
		if err := j.writeRelated("tool_started", map[string]any{"step": n, "tool": name}, toolEventID, ""); err != nil {
			callErr = err
			cancel()
			return claudecode.Reply("event recording failed", true)
		}
		s, err := loop.ExecuteExternal(callCtx, sb, tk.AllowedTools, n, name, input, func(phase string, r sandbox.Result) {
			tr.Commands = append(tr.Commands, trace.Command{Phase: phase, Actor: trace.ActorFor(phase), Step: n, Result: r})
		})
		tr.Steps = append(tr.Steps, s)
		if err != nil {
			_ = j.writeRelated("tool_failed", s, "", toolEventID)
			callErr = err
			cancel()
			return claudecode.Reply("APG tool execution failed", true)
		}
		if s.Verdict == trace.StepDenied {
			denied++
		}
		sr, err := checker.AfterStep(callCtx, n)
		tr.Steps[len(tr.Steps)-1].WorkspaceChanged = sr.Changed
		if writeErr := j.writeRelated("tool_finished", tr.Steps[len(tr.Steps)-1], "", toolEventID); writeErr != nil {
			callErr = writeErr
			cancel()
			return claudecode.Reply("event recording failed", true)
		}
		if err == nil && sr.Ran {
			err = j.writeRelated("check_finished", checker.Runs[len(checker.Runs)-1], "", toolEventID)
		}
		if err != nil {
			callErr = err
			cancel()
			return claudecode.Reply("APG verification failed", true)
		}
		if sr.Passed {
			reason = trace.ReasonCheckPassed
			return claudecode.Reply(s.Output+"\nAPG independent check passed. Finish now.", s.IsError)
		}
		if denied >= tk.Limits.MaxPolicyViolations {
			reason = trace.ReasonPolicyViolationLimit
			cancel()
		}
		if sr.Ran {
			s.Output += "\n" + loop.NotCompleteNote
		}
		return claudecode.Reply(s.Output, s.IsError)
	}
	cfg.Event = func(e claudecode.Event) error { return j.write("agent_event", e) }
	result, runErr := a.run(agentCtx, cfg)
	info := tr.ExternalAgent
	info.Version, info.Model, info.SessionID = result.Version, result.Model, result.SessionID
	info.ResultSubtype, info.Turns, info.EstimatedCostUSD = result.Subtype, result.Turns, result.CostUSD
	info.CostReported = result.CostReported
	if runErr != nil {
		info.Error = runErr.Error()
	}
	if err := j.write("agent_finished", info); err != nil {
		return "", err
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	// Timeout during a tool still ends as a budget limit, with a final check.
	if errors.Is(agentCtx.Err(), context.DeadlineExceeded) && reason != trace.ReasonCheckPassed {
		return trace.ReasonTimeout, nil
	}
	if callErr != nil {
		return "", callErr
	}
	if reason != "" {
		return reason, nil
	}
	switch result.Subtype {
	case "error_max_turns":
		return trace.ReasonBudgetSteps, nil
	case "error_max_budget_usd":
		return trace.ReasonBudgetCost, nil
	}
	return "", runErr
}

package main

import (
	"context"
	"os"
	"path/filepath"

	"github.com/tushar-patel28/agent-proving-ground/contracts"
	"github.com/tushar-patel28/agent-proving-ground/internal/gate"
	"github.com/tushar-patel28/agent-proving-ground/internal/loop"
	"github.com/tushar-patel28/agent-proving-ground/internal/sandbox"
	"github.com/tushar-patel28/agent-proving-ground/internal/stop"
	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

// agentAdapter is the run-level contract. Adapters declare what they can
// report, execute under a cancellable context, write incremental events, and
// report artifacts. Each adapter owns its execution strategy; the native
// strategy preserves a separate frozen export and evaluator.
type agentAdapter interface {
	Configuration() agentConfiguration
	Capabilities() agentCapabilities
	JournalDir() string
	Run(context.Context, task, *gate.Config) *trace.Trace
	Artifacts(*trace.Trace) []agentArtifact
}

func executeAdapter(ctx context.Context, adapter agentAdapter, tk task, g *gate.Config) *trace.Trace {
	return adapter.Run(ctx, tk, g)
}

// agentPhase is the smaller contract for agents that use an APG-prepared
// sandbox and checker. Both implementations receive the same event sink.
type agentPhase interface {
	Configuration() agentConfiguration
	Capabilities() agentCapabilities
	JournalDir() string
	Execute(context.Context, agentEnvironment) (trace.ExitReason, error)
	Artifacts(*trace.Trace) []agentArtifact
}

type agentConfiguration struct {
	Name           string  `json:"name"`
	Mode           string  `json:"mode"`
	Model          string  `json:"model,omitempty"`
	Authentication string  `json:"authentication,omitempty"`
	Contract       string  `json:"contract,omitempty"`
	PermissionMode string  `json:"permission_mode,omitempty"`
	MaxCostUSD     float64 `json:"max_cost_usd,omitempty"`
}

// Capabilities describe available evidence, not promises about its quality.
type agentCapabilities struct {
	ToolEvents       bool `json:"tool_events"`
	AgentMessages    bool `json:"agent_messages"`
	LogEvents        bool `json:"log_events"`
	WorkspaceChanges bool `json:"workspace_changes"`
	FinalArtifacts   bool `json:"final_artifacts"`
	Cancellation     bool `json:"cancellation"`
}

type agentArtifact struct {
	Kind string `json:"kind"`
	Path string `json:"path"`
}

// A sink is supplied by the runner, so adapters do not own persistence.
// Each write is durable before it returns.
type agentEventSink interface {
	write(string, any) error
	writeRelated(string, any, string, string) error
}

type agentEnvironment struct {
	Sandbox sandbox.Sandbox
	Task    task
	Checker *stop.Checker
	Record  func(string, ...sandbox.Result)
	Trace   *trace.Trace
	Events  agentEventSink
}

type preparedRunAdapter struct {
	agent   agentPhase
	sandbox sandbox.Sandbox
	pod     string
}

func (a preparedRunAdapter) Configuration() agentConfiguration { return a.agent.Configuration() }
func (a preparedRunAdapter) Capabilities() agentCapabilities   { return a.agent.Capabilities() }
func (a preparedRunAdapter) JournalDir() string                { return a.agent.JournalDir() }
func (a preparedRunAdapter) Artifacts(tr *trace.Trace) []agentArtifact {
	return a.agent.Artifacts(tr)
}
func (a preparedRunAdapter) Run(ctx context.Context, tk task, g *gate.Config) *trace.Trace {
	return runTaskUsingAdapter(ctx, a.sandbox, a.pod, tk, g, a.agent)
}

var _ agentAdapter = preparedRunAdapter{}

// Both execution strategies use this journal envelope and storage layer.
func beginAgentJournal(dir string, tr *trace.Trace, tk task, adapter agentAdapter) (*eventJournal, *os.File, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, nil, err
	}
	path := filepath.Join(dir, tr.RunID+".events.jsonl")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return nil, nil, err
	}
	tr.EventsPath = path
	c := adapter.Configuration()
	j := &eventJournal{f: f, streamID: tr.RunID, source: "controlled:" + c.Name + ":" + c.Mode}
	if err := j.write("run_started", map[string]any{"run_id": tr.RunID, "task": tr.TaskID, "limits": tk.Limits, "configuration": c, "capabilities": adapter.Capabilities()}); err != nil {
		f.Close()
		return nil, nil, err
	}
	return j, f, nil
}

type builtinAdapter struct {
	contract  contracts.Contract
	client    loop.Client
	tracesDir string
}

func (a builtinAdapter) Configuration() agentConfiguration {
	return agentConfiguration{Name: "builtin", Mode: "apg-tools", Model: model, Contract: a.contract.Name}
}
func (a builtinAdapter) Capabilities() agentCapabilities {
	return agentCapabilities{ToolEvents: true, AgentMessages: true, WorkspaceChanges: true, FinalArtifacts: true, Cancellation: true}
}
func (a builtinAdapter) JournalDir() string                        { return a.tracesDir }
func (a builtinAdapter) Artifacts(tr *trace.Trace) []agentArtifact { return gateArtifacts(tr) }

func gateArtifacts(tr *trace.Trace) []agentArtifact {
	if tr.Gate != nil && tr.Gate.ExportedPath != "" {
		return []agentArtifact{{Kind: "patch", Path: tr.Gate.ExportedPath}}
	}
	return nil
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// Existing tests and callers that inject a phase function use this adapter.
// Product execution paths use a concrete adapter with declared capabilities.
type agentFuncAdapter struct {
	run func(context.Context, *stop.Checker, func(string, ...sandbox.Result), *trace.Trace) (trace.ExitReason, error)
}

func (a agentFuncAdapter) Configuration() agentConfiguration {
	return agentConfiguration{Name: "injected", Mode: "test"}
}
func (a agentFuncAdapter) Capabilities() agentCapabilities           { return agentCapabilities{} }
func (a agentFuncAdapter) JournalDir() string                        { return "" }
func (a agentFuncAdapter) Artifacts(tr *trace.Trace) []agentArtifact { return gateArtifacts(tr) }
func (a agentFuncAdapter) Execute(ctx context.Context, env agentEnvironment) (trace.ExitReason, error) {
	return a.run(ctx, env.Checker, env.Record, env.Trace)
}

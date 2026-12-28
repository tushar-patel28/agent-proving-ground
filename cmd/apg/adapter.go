package main

import (
	"context"

	"github.com/tushar-patel28/agent-proving-ground/contracts"
	"github.com/tushar-patel28/agent-proving-ground/internal/loop"
	"github.com/tushar-patel28/agent-proving-ground/internal/sandbox"
	"github.com/tushar-patel28/agent-proving-ground/internal/stop"
	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

// agentAdapter is the execution-phase contract for agents that use APG's
// prepared sandbox and checker. The native Claude Code runner has a different
// container/export lifecycle and is not yet migrated to this contract.
type agentAdapter interface {
	Configuration() agentConfiguration
	Capabilities() agentCapabilities
	JournalDir() string
	Execute(context.Context, agentEnvironment) (trace.ExitReason, error)
	Artifacts(*trace.Trace) []agentArtifact
}

type agentConfiguration struct {
	Name           string `json:"name"`
	Mode           string `json:"mode"`
	Model          string `json:"model,omitempty"`
	Authentication string `json:"authentication,omitempty"`
	Contract       string `json:"contract,omitempty"`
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

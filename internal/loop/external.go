package loop

// This small adapter exposes the existing policy and sandbox tools to external
// agent runners. Claude Code owns its conversation; APG still owns tool execution.
import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/tushar-patel28/agent-proving-ground/internal/policy"
	"github.com/tushar-patel28/agent-proving-ground/internal/sandbox"
	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

type ExternalTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

func ExternalTools(names []string) ([]ExternalTool, error) {
	var tools []ExternalTool
	for _, name := range names {
		d, ok := toolDefs[name]
		if !ok {
			return nil, fmt.Errorf("unknown tool %q", name)
		}
		b, err := json.Marshal(d.InputSchema)
		if err != nil {
			return nil, err
		}
		tools = append(tools, ExternalTool{Name: name, Description: d.Description.Value, InputSchema: b})
	}
	return tools, nil
}

func ExecuteExternal(ctx context.Context, sb sandbox.Sandbox, allowed []string, n int, name string, input json.RawMessage, rec func(string, sandbox.Result)) (trace.Step, error) {
	s := trace.Step{N: n, Tool: name, Input: truncate(string(input))}
	d, err := policy.New(allowed).Check(ctx, name, input, resolver(sb, func(r sandbox.Result) { rec(trace.PhasePolicy, r) }))
	if err != nil {
		return s, err
	}
	if !d.Allowed {
		s.Verdict, s.Rule, s.Reason = trace.StepDenied, d.Rule, d.Reason
		s.Output, s.IsError = "denied: "+d.Reason, true
		return s, nil
	}
	s.Verdict = trace.StepAllowed
	o, err := runTool(ctx, sb, d, name, input, func(r sandbox.Result) { rec(trace.PhaseAgent, r) })
	s.Output, s.ExitCode, s.IsError = o.text, o.exitCode, o.isError
	return s, err
}

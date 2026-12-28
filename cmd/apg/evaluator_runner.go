package main

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/tushar-patel28/agent-proving-ground/internal/sandbox"
	"github.com/tushar-patel28/agent-proving-ground/internal/stop"
	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

type evaluationOutcome struct {
	Check   trace.Check
	Runs    []trace.CheckRun
	Verdict string
}

// A fresh evaluator receives only the frozen output and the chosen checker.
// Neither the agent container nor its credentials are reused.
func evaluateSnapshot(ctx context.Context, evaluator *sandbox.Docker, snapshot, check string, record func(string, ...sandbox.Result)) (evaluationOutcome, error) {
	rs, err := evaluator.Start(ctx)
	record(trace.PhaseStart, rs...)
	if err != nil {
		return evaluationOutcome{}, err
	}
	r, err := evaluator.CopyIn(ctx, snapshot+string(filepath.Separator)+".", "/workspace")
	record(trace.PhaseSetup, r)
	if err != nil {
		return evaluationOutcome{}, err
	}
	checker := stop.New(evaluator, check, record)
	if err := checker.Baseline(ctx); err != nil {
		return evaluationOutcome{Runs: checker.Runs}, err
	}
	code, err := checker.Run(ctx, trace.TriggerFinal, 0)
	outcome := evaluationOutcome{Runs: checker.Runs}
	if err != nil {
		return outcome, fmt.Errorf("separate evaluator: %w", err)
	}
	outcome.Check = trace.Check{Ran: true, ExitCode: &code}
	outcome.Verdict = trace.VerdictFail
	if code == 0 {
		outcome.Verdict = trace.VerdictPass
	}
	return outcome, nil
}

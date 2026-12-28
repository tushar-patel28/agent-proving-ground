package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/tushar-patel28/agent-proving-ground/contracts"
	"github.com/tushar-patel28/agent-proving-ground/internal/eventstore"
	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

type pauseAfterToolClient struct {
	exitClient
	paused chan struct{}
}

func (c *pauseAfterToolClient) New(ctx context.Context, params anthropic.MessageNewParams) (*anthropic.Message, error) {
	if c.newCalls == 0 {
		return c.exitClient.New(ctx, params)
	}
	close(c.paused)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestBuiltinAdapterJournalsToolBeforeRunEnds(t *testing.T) {
	dir := t.TempDir()
	client := &pauseAfterToolClient{exitClient: exitClient{replies: []reply{ls}, counts: []int64{100}}, paused: make(chan struct{})}
	sb := &exitSandbox{checkExit: 1}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan *trace.Trace, 1)
	go func() {
		done <- runTaskWithJournal(ctx, sb, "apg-adapter", exitTask(roomy), contracts.MustGet(contracts.Default), client, nil, dir)
	}()
	select {
	case <-client.paused:
	case <-time.After(5 * time.Second):
		t.Fatal("second model call never started")
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*.events.jsonl"))
	if err != nil || len(paths) != 1 {
		t.Fatalf("journals: %v, %v", paths, err)
	}
	events, err := eventstore.Read(paths[0])
	if err != nil || len(events) < 3 {
		t.Fatalf("in-progress journal: %+v, %v", events, err)
	}
	var started, finished eventstore.Event
	for _, e := range events {
		if e.Type == "tool_started" {
			started = e
		}
		if e.Type == "tool_finished" {
			finished = e
		}
		if e.Type == "run_finished" {
			t.Fatal("run finished before cancellation")
		}
	}
	if started.ID == "" || finished.ParentID != started.ID || started.ParentID != events[0].ID {
		t.Fatalf("tool relationships: %+v", events)
	}
	cancel()
	select {
	case tr := <-done:
		if tr.EventsPath != paths[0] || tr.ExitReason != trace.ReasonError || !sb.stopped {
			t.Fatalf("trace after cancellation: %+v", tr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not stop the run")
	}
}

func TestBuiltinAdapterJournalAndTraceAgree(t *testing.T) {
	dir := t.TempDir()
	client := &exitClient{replies: []reply{ls, done}, counts: []int64{100}}
	tr := runTaskWithJournal(context.Background(), &exitSandbox{checkExit: 1}, "apg-adapter", exitTask(roomy), contracts.MustGet(contracts.Default), client, nil, dir)
	if tr.EventsPath == "" || tr.ExitReason != trace.ReasonCheckFailed || len(tr.Steps) != 2 {
		t.Fatalf("trace: %+v", tr)
	}
	if _, err := trace.Write(t.TempDir(), tr); err != nil {
		t.Fatal(err)
	}
	events, err := eventstore.Read(tr.EventsPath)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range events {
		seen[e.Type] = true
		if e.StreamID != tr.RunID || e.Source != "controlled:builtin:apg-tools" {
			t.Fatalf("wrong event stream: %+v", e)
		}
	}
	for _, kind := range []string{"run_started", "tool_started", "tool_finished", "agent_message", "agent_finished", "check_finished", "run_finished"} {
		if !seen[kind] {
			t.Fatalf("missing %s in %+v", kind, events)
		}
	}
}

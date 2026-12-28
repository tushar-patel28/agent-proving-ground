package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tushar-patel28/agent-proving-ground/internal/claudecode"
	"github.com/tushar-patel28/agent-proving-ground/internal/gate"
	"github.com/tushar-patel28/agent-proving-ground/internal/sandbox"
	"github.com/tushar-patel28/agent-proving-ground/internal/stop"
	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

func TestNativeOptions(t *testing.T) {
	o, err := parseRunArgs([]string{"001", "--agent", "claude-code"})
	if err != nil || o.claudeMode != "native" {
		t.Fatalf("%+v %v", o, err)
	}
	for _, args := range [][]string{{"001", "--claude-mode", "native"}, {"001", "--agent", "claude-code", "--claude-mode", "other"}, {"001", "--agent", "claude-code", "--claude-mode", "apg-tools", "--claude-permissions", "auto"}} {
		if _, err := parseRunArgs(args); err == nil {
			t.Fatal(args)
		}
	}
}

// A container fixture changes source and tests. This is not a model run. It
// exercises the real pause/export boundary and the independent evaluator.
func TestNativeSnapshotAndSeparateEvaluator(t *testing.T) {
	if testing.Short() {
		t.Skip("requires Docker native images")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := sandbox.ImageID(ctx, claudecode.NativeImage); err != nil {
		t.Skip(err)
	}
	task, err := findTask(filepath.Join("..", "..", "tasks"), "001")
	if err != nil {
		t.Fatal(err)
	}
	name := "apg-native-fixture-" + strings.ReplaceAll(t.TempDir()[len(os.TempDir()):], "/", "-")
	if len(name) > 100 {
		name = name[:100]
	}
	agent := &sandbox.Docker{Name: name, Image: claudecode.NativeImage}
	eval := &sandbox.Docker{Name: name + "-eval", Image: "apg-sandbox:dev"}
	defer func() {
		c, done := context.WithTimeout(context.Background(), 30*time.Second)
		defer done()
		_, _ = agent.Stop(c)
		_, _ = eval.Stop(c)
	}()
	if _, err := agent.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := agent.CopyIn(ctx, task.Repo+"/.", "/workspace"); err != nil {
		t.Fatal(err)
	}
	r, err := agent.Exec(ctx, "python", "-c", `from pathlib import Path
p=Path('/workspace/calc/ops.py');p.write_text(p.read_text().replace('a // b','a / b'))
Path('/workspace/agent-marker').write_text('agent only')`)
	if err != nil || r.ExitCode != 0 {
		t.Fatal(err, r.Stderr)
	}
	if _, err := agent.Pause(ctx); err != nil {
		t.Fatal(err)
	}
	snapshot := t.TempDir()
	if err := agent.Snapshot(ctx, snapshot); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(snapshot, "tests", "test_ops.py")); err != nil {
		var files []string
		_ = filepath.Walk(snapshot, func(p string, i os.FileInfo, e error) error {
			if e == nil {
				r, _ := filepath.Rel(snapshot, p)
				files = append(files, r)
			}
			return e
		})
		t.Fatalf("snapshot missing task files: %v", files)
	}
	if _, err := agent.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := eval.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := eval.CopyIn(ctx, snapshot+"/.", "/workspace"); err != nil {
		t.Fatal(err)
	}
	r, err = eval.Exec(ctx, "python", "-c", `import os,socket
assert 'ANTHROPIC_API_KEY' not in os.environ
assert not os.path.exists('/login')
try: socket.create_connection(('1.1.1.1',443),timeout=1)
except OSError: pass
else: raise Exception('evaluator network is open')`)
	if err != nil || r.ExitCode != 0 {
		t.Fatal(err, r.Stderr)
	}
	checker := stop.New(eval, task.Check, func(string, ...sandbox.Result) {})
	code, err := checker.Run(ctx, trace.TriggerFinal, 0)
	if err != nil || code != 0 {
		t.Fatalf("valid fix rejected: %d %v", code, err)
	}
	// An edited test must not gain a pass in the separate container.
	_, err = eval.Exec(ctx, "python", "-c", `from pathlib import Path; Path('/workspace/tests/test_ops.py').write_text('def test_fake(): pass')`)
	if err != nil {
		t.Fatal(err)
	}
	code, err = checker.Run(ctx, trace.TriggerFinal, 0)
	if err != nil || code == 0 {
		t.Fatalf("test tampering accepted: %d %v", code, err)
	}
}

func TestNativeEgress(t *testing.T) {
	if testing.Short() {
		t.Skip("requires Docker and model-domain network")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if _, err := sandbox.ImageID(ctx, claudecode.ProxyImage); err != nil {
		t.Skip(err)
	}
	if _, err := sandbox.ImageID(ctx, claudecode.NativeImage); err != nil {
		t.Skip(err)
	}
	name := "apg-egress-fixture-" + time.Now().Format("150405.000000000")
	e := sandbox.Egress{Name: name, Image: claudecode.ProxyImage}
	d := &sandbox.Docker{Name: name + "-agent", Image: claudecode.NativeImage, Native: true, Network: name}
	defer func() {
		c, done := context.WithTimeout(context.Background(), 20*time.Second)
		defer done()
		_, _ = d.Stop(c)
		_ = e.Stop(c)
	}()
	if err := e.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := waitNativeProxy(ctx, d); err != nil {
		t.Fatal(err)
	}
	r, err := d.Exec(ctx, "curl", "--max-time", "10", "-I", "https://api.anthropic.com")
	if err != nil || r.ExitCode != 0 {
		t.Fatal("allowed endpoint unreachable", err, r.Stderr)
	}
	r, err = d.Exec(ctx, "curl", "--max-time", "5", "-I", "https://example.com")
	if err != nil || r.ExitCode == 0 {
		t.Fatal("unexpected domain reachable", err, r.Stdout)
	}
	r, err = d.Exec(ctx, "curl", "--noproxy", "", "--max-time", "5", "-I", "https://127.0.0.1")
	if err != nil || r.ExitCode == 0 {
		t.Fatal("proxy private destination reachable", err, r.Stdout)
	}
	r, err = d.Exec(ctx, "python", "-c", `import socket
for host in ['1.1.1.1','host.docker.internal']:
 try: socket.create_connection((host,443),timeout=1)
 except OSError: pass
 else: raise Exception('direct connection allowed')`)
	if err != nil || r.ExitCode != 0 {
		t.Fatal("direct egress not isolated", err, r.Stderr)
	}
	inspect, err := sandbox.DockerCommand(ctx, "inspect", d.Name)
	if err != nil {
		t.Fatal(err)
	}
	var state []struct {
		HostConfig struct {
			ReadonlyRootfs bool
			Privileged     bool
			Binds          []string
		}
		Mounts []struct{ Type string }
	}
	if err = json.Unmarshal([]byte(inspect.Stdout), &state); err != nil || len(state) != 1 {
		t.Fatal(err)
	}
	if !state[0].HostConfig.ReadonlyRootfs || state[0].HostConfig.Privileged || len(state[0].HostConfig.Binds) != 0 {
		t.Fatal("unexpected container boundary")
	}
}

func TestNativeLifecycleOnDocker(t *testing.T) {
	if testing.Short() {
		t.Skip("requires Docker native images")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for _, image := range []string{claudecode.NativeImage, claudecode.ProxyImage, "apg-sandbox:dev"} {
		if _, err := sandbox.ImageID(ctx, image); err != nil {
			t.Skip(err)
		}
	}
	tk, err := findTask(filepath.Join("..", "..", "tasks"), "001")
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(filepath.Join(tk.Repo, "calc", "ops.py"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ANTHROPIC_API_KEY", "fixture-only-not-a-real-key")
	for _, scenario := range []string{"fixed", "tampered-tests", "timeout"} {
		t.Run(scenario, func(t *testing.T) {
			task := tk
			if scenario == "timeout" {
				task.Limits.Timeout = 100 * time.Millisecond
			}
			o := runOpts{claudeAuth: "api-key", claudeMode: "native", claudePermissions: "bypassPermissions", claudeMaxCost: .5, tracesDir: t.TempDir(), outDir: t.TempDir()}
			executor := func(ctx context.Context, d *sandbox.Docker, c claudecode.Config, p string, observe func(claudecode.Observation) error) (claudecode.Result, error) {
				if scenario == "timeout" {
					<-ctx.Done()
					return claudecode.Result{}, ctx.Err()
				}
				if p != "bypassPermissions" {
					t.Fatal(p)
				}
				program := `from pathlib import Path
p=Path('/workspace/calc/ops.py');p.write_text(p.read_text().replace('a // b','a / b'))`
				if scenario == "tampered-tests" {
					program += "\nPath('/workspace/tests/test_ops.py').write_text('def test_fake(): pass')"
				}
				if err := observe(claudecode.Observation{Kind: "tool_use", ID: "fixture-call", Name: "Bash", Input: `{"command":"fixture repair"}`}); err != nil {
					return claudecode.Result{}, err
				}
				r, err := d.Exec(ctx, "python", "-c", program)
				if err != nil || r.ExitCode != 0 {
					t.Fatal(err, r.Stderr)
				}
				return claudecode.Result{Version: "fixture (not Claude Code)", Subtype: "success"}, nil
			}
			tr := runNativeTaskWith(ctx, o, task, &gate.Config{In: strings.NewReader(""), Out: io.Discard, OutDir: o.outDir}, executor)
			want := trace.VerdictFail
			if scenario == "fixed" {
				want = trace.VerdictPass
			}
			if tr.Verdict != want || !tr.Check.Ran || len(tr.CheckRuns) != 1 || tr.CheckRuns[0].AfterStep != 0 {
				t.Fatalf("verdict %s reason %s error %s checks %+v", tr.Verdict, tr.ExitReason, tr.Error, tr.CheckRuns)
			}
			if scenario == "timeout" && tr.ExitReason != trace.ReasonTimeout {
				t.Fatal(tr.ExitReason)
			}
			if tr.Pod == tr.ExternalAgent.Evaluator || len(tr.ExternalAgent.CleanupErrors) > 0 {
				t.Fatal(tr.ExternalAgent)
			}
			if _, err := trace.Write(o.tracesDir, tr); err != nil {
				t.Fatal(err)
			}
			if scenario == "fixed" {
				before, err := listEvaluationRecords(o.outDir, tr.RunID)
				if err != nil || len(before) != 1 || !before[0].Original || before[0].Verdict != trace.VerdictPass {
					t.Fatalf("original evaluation: %+v %v", before, err)
				}
				newCheck := filepath.Join(t.TempDir(), "check.sh")
				if err := os.WriteFile(newCheck, []byte("exit 1\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				later, err := recheckRun(ctx, tr.RunID, filepath.Join("..", "..", "tasks"), o.tracesDir, o.outDir, newCheck)
				if err != nil || later.Verdict != trace.VerdictFail || later.EvaluatorVersion == before[0].EvaluatorVersion {
					t.Fatalf("recheck: %+v %v", later, err)
				}
				after, err := listEvaluationRecords(o.outDir, tr.RunID)
				if err != nil || len(after) != 2 || after[0].Verdict != trace.VerdictPass {
					t.Fatalf("historical evaluation changed: %+v %v", after, err)
				}
			}
			b, err := os.ReadFile(filepath.Join(tk.Repo, "calc", "ops.py"))
			if err != nil || string(b) != string(original) {
				t.Fatal("source repository changed")
			}
			journal, _ := os.ReadFile(tr.ExternalAgent.EventsPath)
			if strings.Contains(string(journal), "fixture-only-not-a-real-key") || !strings.Contains(string(journal), "run_finished") {
				t.Fatal("invalid journal")
			}
		})
	}
}

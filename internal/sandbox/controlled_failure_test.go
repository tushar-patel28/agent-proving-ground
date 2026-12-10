package sandbox

// T6.1 controlled failure: premortem P2, "the NetworkPolicy is not
// enforced, so the pod can reach the internet" (D32).
//
// kindnet enforces the deny-egress NetworkPolicy, but only about 1-2 s
// after a new pod is Ready (T1.2, D19). Start closes that gap by probing
// until egress is blocked. TestControlledFailureP2 removes the wait on
// purpose (skipEgressWait), shows egress open while the policy exists,
// then shows that a pod started the normal way never sees it open.
//
// One command reproduces it (needs the kind cluster; no model calls):
//
//	go test ./internal/sandbox -run TestControlledFailureP2 -v -count=1
//
// -count=1 stops go test from reusing a cached result. Add APG_EVIDENCE=1
// in front to also save the log under evidence/controlled-failure/.

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	p2Window   = 10 * time.Second       // how long each pod is probed
	p2Gap      = 500 * time.Millisecond // pause between probes
	p2Attempts = 3                      // trigger pods to try before "not reproduced"
)

// p2Probe is one run of egressProbe: when it started, measured from the
// moment Start returned, and what it printed ("open" or "blocked").
type p2Probe struct {
	at  time.Duration
	out string
}

// evidenceLog sends every line to t.Log and also keeps it, so the test
// can write the same lines to an evidence file at the end.
type evidenceLog struct {
	t     *testing.T
	lines []string
}

func (e *evidenceLog) logf(format string, args ...any) {
	e.t.Helper()
	s := fmt.Sprintf(format, args...)
	e.t.Log(s)
	e.lines = append(e.lines, s)
}

// probeWindow runs egressProbe right away, then again p2Gap after each
// probe ends, until p2Window has passed since t0. Each probe that cannot
// connect takes about 2 s (its connect timeout), so a blocked pod gets
// fewer probes than an open one.
func probeWindow(ctx context.Context, k *Kind, t0 time.Time) ([]p2Probe, error) {
	var probes []p2Probe
	for time.Since(t0) < p2Window {
		at := time.Since(t0)
		r, err := k.Exec(ctx, egressProbe...)
		if err != nil {
			return probes, fmt.Errorf("probe at +%.2fs: %w", at.Seconds(), err)
		}
		out := strings.TrimSpace(r.Stdout)
		if out != "open" && out != "blocked" {
			return probes, fmt.Errorf("probe at +%.2fs: unexpected result (exit %d): %q %q", at.Seconds(), r.ExitCode, r.Stdout, r.Stderr)
		}
		probes = append(probes, p2Probe{at: at, out: out})
		select {
		case <-ctx.Done():
			return probes, ctx.Err()
		case <-time.After(p2Gap):
		}
	}
	return probes, nil
}

// policyShown returns what "kubectl get networkpolicy" prints for the
// sandbox namespace, and whether deny-all-egress is in it.
func policyShown(ctx context.Context, k *Kind) (string, bool, error) {
	r, err := k.run(ctx, nil, "get", "networkpolicy")
	if err != nil {
		return "", false, err
	}
	out := strings.TrimSpace(r.Stdout + r.Stderr)
	return out, r.ExitCode == 0 && strings.Contains(r.Stdout, "deny-all-egress"), nil
}

func TestControlledFailureP2(t *testing.T) {
	requireKind(t)
	ev := &evidenceLog{t: t}
	// Registered first, so it runs last: after the pods are stopped, when
	// t.Failed() already includes any cleanup error.
	if os.Getenv("APG_EVIDENCE") == "1" {
		started := time.Now().UTC()
		t.Cleanup(func() { writeP2Evidence(t, started, ev.lines) })
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()

	// 1. Trigger: the policy is applied, but Start does not wait for it to
	// be enforced. Probe from the moment Start returns.
	reproduced := false
	for attempt := 1; attempt <= p2Attempts && !reproduced; attempt++ {
		k, err := NewKind()
		if err != nil {
			t.Fatal(err)
		}
		k.skipEgressWait = true
		results := startPod(t, k)
		t0 := time.Now() // Start has returned: kubectl wait reported Ready
		probes, err := probeWindow(ctx, k, t0)
		if err != nil {
			t.Fatal(err)
		}

		ev.logf("trigger %d/%d: pod %s, skipEgressWait on (policy applied, wait for enforcement skipped)", attempt, p2Attempts, k.PodName())
		for _, r := range results {
			ev.logf("  start: %s  (exit %d)", strings.Join(r.Args, " "), r.ExitCode)
			for _, line := range strings.Split(strings.TrimSpace(r.Stdout), "\n") {
				if line != "" {
					ev.logf("    %s", line)
				}
			}
		}
		firstOpen := -1
		for i, p := range probes {
			ev.logf("  probe +%.2fs since Start returned: %s", p.at.Seconds(), p.out)
			if p.out == "open" && firstOpen < 0 {
				firstOpen = i
			}
		}

		// 2. Catch: "open" only counts as P2 if the policy object exists.
		// It was applied before the pod (the apply output above), and it
		// must still be there now.
		shown, present, err := policyShown(ctx, k)
		if err != nil {
			t.Fatal(err)
		}
		ev.logf("  kubectl get networkpolicy -n %s:", k.Namespace)
		for _, line := range strings.Split(shown, "\n") {
			ev.logf("    %s", line)
		}
		if !present {
			t.Fatalf("deny-all-egress is missing: a pod without a policy proves nothing about P2")
		}

		if firstOpen >= 0 {
			reproduced = true
			ev.logf("  P2 REPRODUCED AND CAUGHT: egress was open at +%.2fs while NetworkPolicy deny-all-egress existed", probes[firstOpen].at.Seconds())
		} else {
			ev.logf("  not reproduced on this pod: every probe was blocked")
		}
		// Stop now so trigger pods do not pile up; the cleanup's second
		// Stop is harmless (--ignore-not-found).
		if r, err := k.Stop(ctx); err != nil {
			t.Fatalf("stop %s: %v (%+v)", k.PodName(), err, r)
		}
	}
	if !reproduced {
		// Also what a host without internet would show; TestKindEgressBlocked's
		// control pod checks for that.
		ev.logf("P2 NOT REPRODUCED in %d trigger pods", p2Attempts)
		t.Fatalf("P2 not reproduced in %d trigger pods (no probe was open)", p2Attempts)
	}

	// 3. Recovery: a pod started the normal way. Start waits until egress
	// is blocked (D19); after that, every probe must be blocked.
	k, err := NewKind()
	if err != nil {
		t.Fatal(err)
	}
	results := startPod(t, k)
	t0 := time.Now()
	probes, err := probeWindow(ctx, k, t0)
	if err != nil {
		t.Fatal(err)
	}
	var waited []string
	for _, r := range results {
		if len(r.Args) >= len(egressProbe) && slices.Equal(r.Args[len(r.Args)-len(egressProbe):], egressProbe) {
			waited = append(waited, strings.TrimSpace(r.Stdout))
		}
	}
	ev.logf("recovery: pod %s, started the normal way (wait on)", k.PodName())
	ev.logf("  Start's own probes while it waited: %v", waited)
	opens := 0
	for _, p := range probes {
		ev.logf("  probe +%.2fs since Start returned: %s", p.at.Seconds(), p.out)
		if p.out == "open" {
			opens++
		}
	}
	if opens > 0 {
		ev.logf("RECOVERY FAILED: %d of %d probes open after a normal Start", opens, len(probes))
		t.Errorf("recovery: %d of %d probes open after a normal Start", opens, len(probes))
		return
	}
	ev.logf("recovery held: %d of %d probes blocked after a normal Start", len(probes), len(probes))
}

// writeP2Evidence saves the test's log lines under evidence/controlled-failure/
// with a fixture-output header: date, commit, and how many files were
// uncommitted when it ran. O_EXCL refuses to overwrite an existing file.
func writeP2Evidence(t *testing.T, started time.Time, lines []string) {
	git := func(args ...string) string {
		out, err := exec.Command("git", args...).Output()
		if err != nil {
			return "unknown (" + err.Error() + ")"
		}
		return strings.TrimSpace(string(out))
	}
	root := git("rev-parse", "--show-toplevel")
	if !filepath.IsAbs(root) {
		t.Errorf("evidence: cannot find the repo root: %s", root)
		return
	}
	dirty := 0
	if s := git("status", "--porcelain"); s != "" && !strings.HasPrefix(s, "unknown") {
		dirty = len(strings.Split(s, "\n"))
	}
	result := "PASS"
	if t.Failed() {
		result = "FAIL"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# Fixture output: TestControlledFailureP2 on real kind pods (no model). T6.1 controlled failure, premortem P2 (D32).\n")
	fmt.Fprintf(&b, "# Date: %s\n", started.Format(time.RFC3339))
	fmt.Fprintf(&b, "# Commit: %s  uncommitted changes when it ran: %d\n", git("rev-parse", "HEAD"), dirty)
	fmt.Fprintf(&b, "# Command: APG_EVIDENCE=1 go test ./internal/sandbox -run TestControlledFailureP2 -v -count=1\n")
	fmt.Fprintf(&b, "# Result: %s\n\n", result)
	for _, l := range lines {
		b.WriteString(l + "\n")
	}

	dir := filepath.Join(root, "evidence", "controlled-failure")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Errorf("evidence: %v", err)
		return
	}
	path := filepath.Join(dir, started.Format("20060102T150405Z")+"-p2.txt")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		t.Errorf("evidence: %v", err)
		return
	}
	defer f.Close()
	if _, err := f.WriteString(b.String()); err != nil {
		t.Errorf("evidence: %v", err)
		return
	}
	t.Logf("evidence written: %s", path)
}

// TestEgressSwitchesTestOnly checks that the two egress switches stay
// test-only. It needs no cluster, so it always runs.
//  1. NewKind, the only constructor, never sets them.
//  2. No non-test file in this package ever writes them, so no exported
//     function or method can turn them on. (Other packages, cmd/apg
//     included, cannot even name an unexported field: the compiler refuses.)
func TestEgressSwitchesTestOnly(t *testing.T) {
	for i := 0; i < 100; i++ {
		k, err := NewKind()
		if err != nil {
			t.Fatal(err)
		}
		if k.skipEgressWait || k.skipEgressPolicy {
			t.Fatalf("NewKind set a switch: skipEgressWait=%v skipEgressPolicy=%v", k.skipEgressWait, k.skipEgressPolicy)
		}
	}

	switches := map[string]bool{"skipEgressWait": true, "skipEgressPolicy": true}
	// fieldName returns the field name if e is x.skipEgress... or a bare
	// skipEgress... identifier, and "" otherwise.
	fieldName := func(e ast.Expr) string {
		switch v := e.(type) {
		case *ast.SelectorExpr:
			if switches[v.Sel.Name] {
				return v.Sel.Name
			}
		case *ast.Ident:
			if switches[v.Name] {
				return v.Name
			}
		}
		return ""
	}

	files, err := filepath.Glob("*.go") // go test runs in the package directory
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet() // records positions, for error messages
	checked := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		// ast.Inspect visits every node of the file's syntax tree.
		ast.Inspect(f, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.AssignStmt: // k.skipEgressWait = true
				for _, lhs := range v.Lhs {
					if s := fieldName(lhs); s != "" {
						t.Errorf("%s: non-test code writes %s", fset.Position(lhs.Pos()), s)
					}
				}
			case *ast.KeyValueExpr: // Kind{skipEgressWait: true}
				if s := fieldName(v.Key); s != "" {
					t.Errorf("%s: non-test code sets %s in a literal", fset.Position(v.Pos()), s)
				}
			case *ast.UnaryExpr: // &k.skipEgressWait, which could be written through
				if v.Op == token.AND {
					if s := fieldName(v.X); s != "" {
						t.Errorf("%s: non-test code takes the address of %s", fset.Position(v.Pos()), s)
					}
				}
			}
			return true // keep walking into child nodes
		})
	}
	if checked == 0 {
		t.Fatal("no non-test files found to check")
	}
}

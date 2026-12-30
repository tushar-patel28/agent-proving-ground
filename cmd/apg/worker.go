package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/tushar-patel28/agent-proving-ground/internal/eventstore"
	"github.com/tushar-patel28/agent-proving-ground/internal/gate"
	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

const workerUsage = "usage: apg worker --server http://127.0.0.1:8765 --token-file path [--agents claude-code,codex] [--tasks dir] [--traces dir] [--out dir] [--once]"

type remoteWorker struct {
	server, token, id, tasksDir, tracesDir, outDir string
	client                                         *http.Client
	agents                                         []string
	run                                            func(context.Context, runOpts, task, *gate.Config) *trace.Trace
}

type workerHTTPError struct {
	Status  int
	Message string
}

func (e workerHTTPError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.Status, e.Message) }

type workerPermanentError struct{ error }

func transientWorkerError(err error) bool {
	var permanent workerPermanentError
	if errors.As(err, &permanent) {
		return false
	}
	var httpErr workerHTTPError
	if errors.As(err, &httpErr) {
		return httpErr.Status >= 500 || httpErr.Status == 429
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var urlErr *url.Error
	return errors.As(err, &urlErr) // connection loss or request timeout
}

func (w *remoteWorker) post(ctx context.Context, path string, payload any, result any) (int, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", w.server+path, bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+w.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := w.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return resp.StatusCode, workerHTTPError{Status: resp.StatusCode, Message: strings.TrimSpace(string(body))}
	}
	if result != nil && resp.StatusCode != 204 {
		err = json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(result)
		if err != nil {
			return resp.StatusCode, workerHTTPError{Status: 503, Message: "incomplete worker response: " + err.Error()}
		}
	}
	return resp.StatusCode, err
}

func (w *remoteWorker) claim(ctx context.Context) (*webJob, error) {
	var j webJob
	status, err := w.post(ctx, "/api/worker/claim", map[string]any{"worker_id": w.id, "agents": w.agents}, &j)
	if err != nil {
		return nil, err
	}
	if status == 204 {
		return nil, nil
	}
	if j.SchemaVersion != 1 || j.ClaimID == "" || j.TaskVersion == "" {
		return nil, errors.New("invalid job contract")
	}
	return &j, nil
}

func (w *remoteWorker) heartbeat(ctx context.Context, j *webJob, runID string) (bool, error) {
	var reply struct {
		CancelRequested bool       `json:"cancel_requested"`
		LeaseUntil      time.Time  `json:"lease_until"`
		AttemptDeadline *time.Time `json:"attempt_deadline"`
	}
	_, err := w.post(ctx, "/api/worker/jobs/"+j.ID+"/heartbeat", map[string]string{"claim_id": j.ClaimID, "run_id": runID}, &reply)
	if err == nil {
		j.LeaseUntil = &reply.LeaseUntil
		j.AttemptDeadline = reply.AttemptDeadline
	}
	return reply.CancelRequested, err
}

func (w *remoteWorker) sendEvents(ctx context.Context, j *webJob, runID string, sent *int) error {
	if runID == "" {
		return nil
	}
	events, err := eventstore.Read(filepath.Join(w.tracesDir, runID+".events.jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for start := *sent; start < len(events); {
		end := start + 100
		if end > len(events) {
			end = len(events)
		}
		var reply struct {
			EventSeq int `json:"event_seq"`
		}
		_, err = w.post(ctx, "/api/worker/jobs/"+j.ID+"/events", map[string]any{"claim_id": j.ClaimID, "run_id": runID, "events": events[start:end]}, &reply)
		if err != nil {
			return err
		}
		if reply.EventSeq < end {
			return errors.New("server did not accept all events")
		}
		*sent = end
		start = end
	}
	return nil
}

func (w *remoteWorker) upload(ctx context.Context, j *webJob, runID, kind, rel string, b []byte) error {
	sum := sha256.Sum256(b)
	req, err := http.NewRequestWithContext(ctx, "POST", w.server+"/api/worker/jobs/"+j.ID+"/artifact/"+kind, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+w.token)
	req.Header.Set("X-APG-Claim", j.ClaimID)
	req.Header.Set("X-APG-Run", runID)
	req.Header.Set("X-APG-SHA256", hex.EncodeToString(sum[:]))
	if rel != "" {
		req.Header.Set("X-APG-Path", rel)
	}
	resp, err := w.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return workerHTTPError{Status: resp.StatusCode, Message: fmt.Sprintf("upload %s: %s", rel, strings.TrimSpace(string(body)))}
	}
	return nil
}

func (w *remoteWorker) execute(ctx context.Context, j *webJob) error {
	tk, err := findTask(w.tasksDir, j.Task[:3])
	if err != nil {
		return workerPermanentError{err}
	}
	version, err := taskVersion(tk)
	if err != nil {
		return workerPermanentError{err}
	}
	if tk.ID != j.Task || version != j.TaskVersion {
		return workerPermanentError{fmt.Errorf("task %s version differs from queued job: worker has %s, job requires %s", j.Task, version, j.TaskVersion)}
	}
	check, err := os.ReadFile(tk.Check)
	if err != nil {
		return workerPermanentError{err}
	}
	if hashBytes(check) != j.CheckSHA256 {
		return workerPermanentError{fmt.Errorf("task %s checker differs from queued job", j.Task)}
	}
	if j.Settings.Name != j.Agent || j.Settings.Mode != "native" || j.Settings.Auth != "login" {
		return workerPermanentError{errors.New("unsupported job agent settings")}
	}
	opts := runOpts{agent: j.Settings.Name, claudeMode: "native", claudeAuth: "login", claudeModel: j.Settings.Model, claudeMaxCost: j.Settings.MaxCostUSD, claudePermissions: "bypassPermissions", codexAuth: "login", codexModel: j.Settings.Model, tasksDir: w.tasksDir, tracesDir: w.tracesDir, outDir: w.outDir}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	runID := make(chan string, 1)
	opts.webStarted = func(id string) { runID <- id }
	result := make(chan *trace.Trace, 1)
	go func() {
		result <- w.run(runCtx, opts, tk, &gate.Config{In: strings.NewReader(""), Out: io.Discard, Interactive: false, OutDir: w.outDir})
	}()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	id := ""
	sent := 0
	for {
		select {
		case id = <-runID:
			hctx, c := context.WithTimeout(ctx, 10*time.Second)
			stop, err := w.heartbeat(hctx, j, id)
			c()
			if err != nil {
				if !transientWorkerError(err) || j.LeaseUntil == nil || !j.LeaseUntil.After(time.Now()) {
					cancel()
					return err
				}
			}
			if stop {
				cancel()
			}
		case <-ticker.C:
			hctx, c := context.WithTimeout(ctx, 10*time.Second)
			stop, herr := w.heartbeat(hctx, j, id)
			if herr == nil {
				herr = w.sendEvents(hctx, j, id, &sent)
			}
			c()
			if herr != nil {
				if !transientWorkerError(herr) || j.LeaseUntil == nil || !j.LeaseUntil.After(time.Now()) {
					cancel()
					return herr
				}
				continue
			}
			if stop {
				cancel()
			}
		case tr := <-result:
			if tr == nil {
				return errors.New("agent returned no trace")
			}
			if id == "" {
				id = tr.RunID
			}
			if tr.RunID != id || tr.TaskID != j.Task {
				return errors.New("agent returned mismatched trace")
			}
			return w.finish(ctx, j, id, &sent, tr)
		case <-ctx.Done():
			cancel()
			return ctx.Err()
		}
	}
}

func (w *remoteWorker) finish(ctx context.Context, j *webJob, runID string, sent *int, tr *trace.Trace) error {
	if _, err := trace.Write(w.tracesDir, tr); err != nil {
		return err
	}
	deadline := time.Now().Add(10 * time.Minute)
	if j.AttemptDeadline != nil {
		deadline = *j.AttemptDeadline
	}
	uploadCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	keepaliveDone := make(chan struct{})
	defer close(keepaliveDone)
	// Uploading a large snapshot must not let the claim expire.
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-keepaliveDone:
				return
			case <-uploadCtx.Done():
				return
			case <-ticker.C:
				hctx, c := context.WithTimeout(uploadCtx, 10*time.Second)
				_, _ = w.post(hctx, "/api/worker/jobs/"+j.ID+"/heartbeat", map[string]string{"claim_id": j.ClaimID, "run_id": runID}, nil)
				c()
			}
		}
	}()
	for {
		err := w.publish(uploadCtx, j, runID, sent)
		if err == nil || !transientWorkerError(err) {
			return err
		}
		select {
		case <-uploadCtx.Done():
			return uploadCtx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func (w *remoteWorker) publish(ctx context.Context, j *webJob, runID string, sent *int) error {
	if _, err := w.heartbeat(ctx, j, runID); err != nil {
		return err
	}
	if err := w.sendEvents(ctx, j, runID, sent); err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(w.tracesDir, runID+".json"))
	if err != nil {
		return err
	}
	if err := w.upload(ctx, j, runID, "trace", "", b); err != nil {
		return err
	}
	root := filepath.Join(w.outDir, runID)
	if err := filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
		if errors.Is(walkErr, os.ErrNotExist) {
			return nil
		}
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("unsupported output artifact %s", path)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return w.upload(ctx, j, runID, "output", filepath.ToSlash(rel), b)
	}); err != nil {
		return err
	}
	for {
		_, err = w.post(ctx, "/api/worker/jobs/"+j.ID+"/complete", map[string]string{"claim_id": j.ClaimID, "run_id": runID}, nil)
		if err == nil || !transientWorkerError(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

func workerMain(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("worker", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	server := fs.String("server", "http://127.0.0.1:8765", "")
	tokenPath := fs.String("token-file", "", "")
	tasks := fs.String("tasks", "tasks", "")
	traces := fs.String("traces", "traces", "")
	out := fs.String("out", "out", "")
	once := fs.Bool("once", false, "")
	agentsFlag := fs.String("agents", "claude-code,codex", "")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || *tokenPath == "" {
		fmt.Fprintln(stderr, workerUsage)
		return exitError
	}
	agents := strings.Split(*agentsFlag, ",")
	seen := map[string]bool{}
	for _, agent := range agents {
		if (agent != "claude-code" && agent != "codex") || seen[agent] {
			fmt.Fprintln(stderr, "worker agents must be claude-code, codex, or both")
			return exitError
		}
		seen[agent] = true
	}
	u, err := url.Parse(*server)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Path != "" {
		fmt.Fprintln(stderr, "invalid worker server URL")
		return exitError
	}
	host, _, err := net.SplitHostPort(u.Host)
	if err != nil {
		host = u.Hostname()
	}
	if u.Scheme == "http" && host != "127.0.0.1" && host != "localhost" && host != "::1" {
		fmt.Fprintln(stderr, "worker credentials require HTTPS or a loopback tunnel")
		return exitError
	}
	tokenBytes, err := os.ReadFile(*tokenPath)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	token := strings.TrimSpace(string(tokenBytes))
	if len(token) < 32 {
		fmt.Fprintln(stderr, "invalid worker token")
		return exitError
	}
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "worker"
	}
	w := remoteWorker{server: strings.TrimRight(*server, "/"), token: token, id: hostname, tasksDir: *tasks, tracesDir: *traces, outDir: *out, client: &http.Client{Timeout: 2 * time.Minute}, run: runSelectedNativeTask, agents: agents}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	for {
		j, err := w.claim(ctx)
		if err != nil {
			fmt.Fprintf(stderr, "apg worker: claim: %v\n", err)
			if *once {
				return exitError
			}
		}
		if j != nil {
			fmt.Fprintf(stdout, "APG worker claimed %s (%s)\n", j.ID, j.Task)
			if err := w.execute(ctx, j); err != nil {
				fmt.Fprintf(stderr, "apg worker: job %s: %v\n", j.ID, err)
				if !transientWorkerError(err) {
					failureCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					_, _ = w.post(failureCtx, "/api/worker/jobs/"+j.ID+"/fail", map[string]string{"claim_id": j.ClaimID, "error": err.Error()}, nil)
					cancel()
				}
				if *once {
					return exitError
				}
			}
			if *once {
				return exitPass
			}
		} else if *once {
			return exitPass
		}
		select {
		case <-ctx.Done():
			return exitPass
		case <-time.After(2 * time.Second):
		}
	}
}

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tushar-patel28/agent-proving-ground/internal/gate"
	"github.com/tushar-patel28/agent-proving-ground/internal/trace"
)

const webUsage = "usage: apg web [--port 8765] [--tasks dir] [--traces dir] [--out dir] [--observed dir]"

type webApp struct {
	mu                          sync.Mutex
	jobs                        map[string]*webJob
	jobStore                    webJobStore
	active                      bool
	ctx                         context.Context
	tasksDir, tracesDir, outDir string
	observedDir                 string
	run                         func(context.Context, runOpts, task, *gate.Config) *trace.Trace
}

func newWebApp(tasksDir, tracesDir, outDir string) (*webApp, error) {
	store := webJobStore{dir: filepath.Join(tracesDir, "jobs")}
	jobs, err := store.load(tracesDir, outDir)
	if err != nil {
		return nil, fmt.Errorf("load jobs: %w", err)
	}
	return &webApp{jobs: jobs, jobStore: store, ctx: context.Background(), tasksDir: tasksDir, tracesDir: tracesDir, outDir: outDir, observedDir: observedDefault, run: runSelectedNativeTask}, nil
}

func runSelectedNativeTask(ctx context.Context, o runOpts, tk task, g *gate.Config) *trace.Trace {
	if o.agent == "codex" {
		return runCodexTask(ctx, o, tk, g)
	}
	return runNativeTask(ctx, o, tk, g)
}
func (a *webApp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; script-src 'self'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'")
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil || host != "127.0.0.1" {
		http.Error(w, "local host required", 403)
		return
	}
	if r.Method == http.MethodPost {
		if r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "invalid origin or content type", 403)
			return
		}
	}
	switch {
	case r.URL.Path == "/" && r.Method == http.MethodGet:
		serveWebAsset(w, "index.html", "text/html; charset=utf-8")
	case r.URL.Path == "/app.css" && r.Method == http.MethodGet:
		serveWebAsset(w, "app.css", "text/css; charset=utf-8")
	case r.URL.Path == "/app.js" && r.Method == http.MethodGet:
		serveWebAsset(w, "app.js", "text/javascript; charset=utf-8")
	case r.URL.Path == "/api/tasks" && r.Method == http.MethodGet:
		a.tasks(w)
	case r.URL.Path == "/api/runs" && r.Method == http.MethodGet:
		a.runs(w)
	case r.URL.Path == "/api/jobs" && r.Method == http.MethodGet:
		a.listJobs(w)
	case r.URL.Path == "/api/observed" && r.Method == http.MethodGet:
		a.observed(w)
	case r.URL.Path == "/api/observed/attach" && r.Method == http.MethodPost:
		a.attachObserved(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/observed/") && r.Method == http.MethodGet:
		a.observedDetail(w, strings.TrimPrefix(r.URL.Path, "/api/observed/"))
	case r.URL.Path == "/api/jobs" && r.Method == http.MethodPost:
		a.start(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/jobs/") && r.Method == http.MethodGet:
		a.job(w, strings.TrimPrefix(r.URL.Path, "/api/jobs/"))
	case strings.HasPrefix(r.URL.Path, "/api/runs/") && r.Method == http.MethodGet:
		a.runDetail(w, strings.TrimPrefix(r.URL.Path, "/api/runs/"))
	default:
		http.NotFound(w, r)
	}
}
func sendJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func webError(w http.ResponseWriter, status int, msg string) {
	sendJSON(w, status, map[string]string{"error": msg})
}
func (a *webApp) tasks(w http.ResponseWriter) {
	entries, err := os.ReadDir(a.tasksDir)
	if err != nil {
		webError(w, 500, "cannot read tasks")
		return
	}
	type item struct {
		ID, Goal       string
		MaxSteps       int
		TimeoutSeconds float64
	}
	items := []item{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		id := entry.Name()
		if len(id) < 3 {
			continue
		}
		tk, err := findTask(a.tasksDir, id[:3])
		if err != nil || tk.ID != id {
			continue
		}
		items = append(items, item{tk.ID, tk.Goal, tk.Limits.MaxSteps, tk.Limits.Timeout.Seconds()})
	}
	sendJSON(w, 200, items)
}
func (a *webApp) runs(w http.ResponseWriter) {
	entries, err := os.ReadDir(a.tracesDir)
	if errors.Is(err, os.ErrNotExist) {
		sendJSON(w, 200, []any{})
		return
	}
	if err != nil {
		webError(w, 500, "cannot read runs")
		return
	}
	type item struct {
		ID, Task, Verdict, Reason, Agent string
		StartedAt                        time.Time
	}
	items := []item{}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		f, err := os.Open(filepath.Join(a.tracesDir, entry.Name()))
		if err != nil {
			continue
		}
		var h struct {
			RunID         string    `json:"run_id"`
			TaskID        string    `json:"task_id"`
			Verdict       string    `json:"verdict"`
			ExitReason    string    `json:"exit_reason"`
			StartedAt     time.Time `json:"started_at"`
			ExternalAgent *struct {
				Name string `json:"name"`
				Mode string `json:"mode"`
			} `json:"external_agent"`
		}
		err = json.NewDecoder(io.LimitReader(f, 16<<20)).Decode(&h)
		f.Close()
		if err != nil || h.RunID == "" {
			continue
		}
		agent := "builtin"
		if h.ExternalAgent != nil {
			agent = h.ExternalAgent.Name + " / " + h.ExternalAgent.Mode
		}
		items = append(items, item{h.RunID, h.TaskID, h.Verdict, h.ExitReason, agent, h.StartedAt})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].StartedAt.After(items[j].StartedAt) })
	if len(items) > 100 {
		items = items[:100]
	}
	sendJSON(w, 200, items)
}
func (a *webApp) listJobs(w http.ResponseWriter) {
	a.mu.Lock()
	items := make([]webJob, 0, len(a.jobs))
	for _, j := range a.jobs {
		items = append(items, *j)
	}
	a.mu.Unlock()
	sort.Slice(items, func(i, j int) bool { return items[i].StartedAt.After(items[j].StartedAt) })
	sendJSON(w, 200, items)
}
func (a *webApp) observed(w http.ResponseWriter) {
	sessions, err := listObserved(a.observedDir)
	if err != nil {
		webError(w, 500, "cannot read observed sessions")
		return
	}
	sendJSON(w, 200, sessions)
}
func (a *webApp) observedDetail(w http.ResponseWriter, id string) {
	if strings.HasSuffix(id, "/evaluations") {
		id = strings.TrimSuffix(id, "/evaluations")
		if !observedIDArg.MatchString(id) {
			webError(w, 400, "invalid observed session ID")
			return
		}
		records, err := listEvaluationRecords(a.observedDir, id)
		if err != nil {
			webError(w, 500, "cannot read observed evaluations")
			return
		}
		sendJSON(w, 200, records)
		return
	}
	s, err := readObserved(a.observedDir, id, true)
	if err != nil {
		webError(w, 404, "observed session not found")
		return
	}
	sendJSON(w, 200, s)
}
func (a *webApp) attachObserved(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Project string `json:"project"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || req.Project == "" {
		webError(w, 400, "project path required")
		return
	}
	if len(req.Project) > 2048 {
		webError(w, 400, "project path too long")
		return
	}
	binary, err := os.Executable()
	if err != nil {
		webError(w, 500, "cannot locate APG executable")
		return
	}
	path, err := attachObservedProject(req.Project, a.observedDir, binary)
	if err != nil {
		webError(w, 400, err.Error())
		return
	}
	sendJSON(w, 200, map[string]string{"settings": path})
}
func (a *webApp) job(w http.ResponseWriter, id string) {
	if !runIDArg.MatchString(id) {
		webError(w, 400, "invalid job ID")
		return
	}
	a.mu.Lock()
	j := a.jobs[id]
	if j == nil {
		a.mu.Unlock()
		webError(w, 404, "job not found")
		return
	}
	v := *j
	a.mu.Unlock()
	sendJSON(w, 200, v)
}
func (a *webApp) start(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Task    string  `json:"task"`
		Agent   string  `json:"agent"`
		Model   string  `json:"model"`
		MaxCost float64 `json:"max_cost"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		webError(w, 400, "invalid experiment request")
		return
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		webError(w, 400, "extra request data")
		return
	}
	if len(req.Task) < 3 || !runIDArg.MatchString(req.Task) {
		webError(w, 400, "invalid task")
		return
	}
	if req.Agent == "" {
		req.Agent = "claude-code"
	}
	if req.Agent != "claude-code" && req.Agent != "codex" {
		webError(w, 400, "unsupported agent")
		return
	}
	tk, err := findTask(a.tasksDir, req.Task[:3])
	if err != nil || tk.ID != req.Task {
		webError(w, 400, "task not found")
		return
	}
	if req.Agent == "claude-code" && req.MaxCost == 0 {
		req.MaxCost = .5
	}
	if req.Agent == "claude-code" && (req.MaxCost <= 0 || req.MaxCost > 10) {
		webError(w, 400, "cost cap must be between 0 and 10 USD")
		return
	}
	if req.Agent == "codex" && req.MaxCost != 0 {
		webError(w, 400, "Codex CLI does not support a cost cap")
		return
	}
	if len(req.Model) > 100 || strings.ContainsAny(req.Model, " \t\n\r") {
		webError(w, 400, "invalid model")
		return
	}
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		webError(w, 500, "cannot create job")
		return
	}
	j := &webJob{ID: hex.EncodeToString(b), Task: tk.ID, Agent: req.Agent, State: jobRunning, StartedAt: time.Now().UTC(), Model: req.Model, MaxCostUSD: req.MaxCost}
	a.mu.Lock()
	if a.active {
		a.mu.Unlock()
		webError(w, 409, "an experiment is already running")
		return
	}
	if err := a.jobStore.save(*j); err != nil {
		a.mu.Unlock()
		webError(w, 500, "cannot save experiment job")
		return
	}
	a.active = true
	a.jobs[j.ID] = j
	a.mu.Unlock()
	initial := *j
	opts := runOpts{agent: req.Agent, claudeMode: "native", claudeAuth: "login", claudeModel: req.Model, claudeMaxCost: req.MaxCost, claudePermissions: "bypassPermissions", codexAuth: "login", codexModel: req.Model, tasksDir: a.tasksDir, tracesDir: a.tracesDir, outDir: a.outDir}
	jobCtx, cancel := context.WithCancel(a.ctx)
	var persistErr error
	opts.webStarted = func(id string) {
		a.mu.Lock()
		j.RunID = id
		if err := a.jobStore.save(*j); err != nil {
			persistErr = err
			cancel()
		}
		a.mu.Unlock()
	}
	// The browser connection may close while the experiment continues. Server
	// shutdown cancels all jobs through the parent context passed at startup.
	go func() {
		defer cancel()
		tr := a.run(jobCtx, opts, tk, &gate.Config{In: strings.NewReader(""), Out: io.Discard, Interactive: false, OutDir: a.outDir})
		_, writeErr := trace.Write(a.tracesDir, tr)
		a.mu.Lock()
		finishWebJob(j, tr, writeErr, a.tracesDir, a.outDir)
		if persistErr != nil {
			j.State = jobError
			j.Error = "job progress could not be saved: " + persistErr.Error()
		}
		if err := a.jobStore.save(*j); err != nil {
			j.State = jobError
			j.Error = "job result could not be saved: " + err.Error()
		}
		a.active = false
		a.mu.Unlock()
	}()
	sendJSON(w, 202, initial)
}

func (a *webApp) runDetail(w http.ResponseWriter, tail string) {
	parts := strings.Split(tail, "/")
	id := parts[0]
	if !runIDArg.MatchString(id) {
		webError(w, 400, "invalid run ID")
		return
	}
	if len(parts) == 2 && parts[1] == "events" {
		b, err := os.ReadFile(filepath.Join(a.tracesDir, id+".events.jsonl"))
		if err != nil {
			webError(w, 404, "events not available")
			return
		}
		if len(b) > 8<<20 {
			webError(w, 413, "event journal too large")
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		_, _ = w.Write(b)
		return
	}
	if len(parts) == 2 && parts[1] == "evaluations" {
		records, err := listEvaluationRecords(a.outDir, id)
		if err != nil {
			webError(w, 500, "cannot read evaluations")
			return
		}
		sendJSON(w, 200, records)
		return
	}
	if len(parts) == 2 && parts[1] == "patch" {
		for _, name := range []string{"pending.patch", "approved.patch"} {
			b, err := os.ReadFile(filepath.Join(a.outDir, id, name))
			if err == nil {
				if len(b) > 2<<20 {
					webError(w, 413, "patch too large")
					return
				}
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				_, _ = w.Write(b)
				return
			}
		}
		webError(w, 404, "patch not available")
		return
	}
	if len(parts) != 1 {
		webError(w, 404, "not found")
		return
	}
	f, err := os.Open(filepath.Join(a.tracesDir, id+".json"))
	if err != nil {
		webError(w, 404, "run not available")
		return
	}
	defer f.Close()
	t, err := trace.Decode(io.LimitReader(f, 16<<20))
	if err != nil {
		webError(w, 500, "invalid run trace")
		return
	}
	sendJSON(w, 200, t)
}
func webMain(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("web", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	port := fs.Int("port", 8765, "loopback port")
	tasks := fs.String("tasks", "tasks", "")
	traces := fs.String("traces", "traces", "")
	out := fs.String("out", "out", "")
	observed := fs.String("observed", observedDefault, "")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || *port < 0 || *port > 65535 {
		fmt.Fprintln(stderr, webUsage)
		return exitError
	}
	jobLock, err := (webJobStore{dir: filepath.Join(*traces, "jobs")}).lock()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	defer jobLock.Close()
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(*port)))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	defer listener.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	app, err := newWebApp(*tasks, *traces, *out)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	app.observedDir = *observed
	app.ctx = ctx
	server := &http.Server{Handler: app, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, c := context.WithTimeout(context.Background(), 10*time.Second)
		defer c()
		_ = server.Shutdown(shutdown)
	}()
	fmt.Fprintf(stdout, "APG web UI: http://%s/\n", listener.Addr())
	err = server.Serve(listener)
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(stderr, err)
		return exitError
	}
	return exitPass
}

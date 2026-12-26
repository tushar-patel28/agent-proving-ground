// Package claudecode runs the installed Claude Code CLI. Authentication stays
// with that CLI on the host; model-selected tools operate only through APG MCP.
package claudecode

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type Config struct {
	Binary, Model, Auth, Prompt string
	MaxTurns                    int
	MaxCostUSD                  float64
	Tools                       []Tool
	Call                        func(context.Context, string, json.RawMessage) ToolResult
	// Event receives only selected metadata, never raw thinking, credentials,
	// initialization payloads, or Claude Code's stderr.
	Event func(Event) error
}
type Event struct {
	Type       string   `json:"type"`
	Subtype    string   `json:"subtype,omitempty"`
	SessionID  string   `json:"session_id,omitempty"`
	Model      string   `json:"model,omitempty"`
	Turns      int      `json:"num_turns,omitempty"`
	CostUSD    float64  `json:"total_cost_usd,omitempty"`
	IsError    bool     `json:"is_error,omitempty"`
	Tools      []string `json:"tools,omitempty"`
	MCPServers []struct {
		Name   string `json:"name"`
		Status string `json:"status"`
	} `json:"mcp_servers,omitempty"`
}
type Result struct {
	Version        string  `json:"version"`
	Auth           string  `json:"auth"`
	RequestedModel string  `json:"requested_model,omitempty"`
	Model          string  `json:"model,omitempty"`
	SessionID      string  `json:"session_id,omitempty"`
	Subtype        string  `json:"subtype,omitempty"`
	Turns          int     `json:"turns"`
	CostUSD        float64 `json:"estimated_cost_usd"`
	CostReported   bool    `json:"cost_reported"`
	MaxCostUSD     float64 `json:"max_cost_usd"`
	EventsPath     string  `json:"events_path,omitempty"`
}

func Validate(c Config) error {
	if c.Auth != "login" && c.Auth != "api-key" {
		return errors.New("Claude Code auth must be login or api-key")
	}
	if c.MaxTurns <= 0 || c.MaxCostUSD <= 0 || math.IsNaN(c.MaxCostUSD) || math.IsInf(c.MaxCostUSD, 0) {
		return errors.New("Claude Code turn and cost limits must be positive and finite")
	}
	if c.Auth == "api-key" && os.Getenv("ANTHROPIC_API_KEY") == "" {
		return errors.New("api-key auth requires ANTHROPIC_API_KEY in the environment")
	}
	if _, err := exec.LookPath(binary(c)); err != nil {
		return fmt.Errorf("Claude Code CLI unavailable: %w", err)
	}
	return nil
}
func binary(c Config) string {
	if c.Binary != "" {
		return c.Binary
	}
	return "claude"
}

// Explicit auth avoids accidentally billing an API key when login was requested.
// Provider and model overrides are omitted so this adapter has one known path.
func environment(auth string) []string {
	var env []string
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		if strings.HasPrefix(k, "ANTHROPIC_") || strings.HasPrefix(k, "CLAUDE_CODE_") || k == "CLAUDE_CONFIG_DIR" || k == "CLAUDECODE" {
			continue
		}
		env = append(env, e)
	}
	if auth == "api-key" {
		env = append(env, "ANTHROPIC_API_KEY="+os.Getenv("ANTHROPIC_API_KEY"))
	}
	env = append(env, "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "CLAUDE_CODE_DISABLE_BACKGROUND_TASKS=1", "ENABLE_TOOL_SEARCH=false")
	return env
}
func arguments(c Config, config string) []string {
	args := []string{"-p", "--output-format", "stream-json", "--verbose", "--tools", "", "--strict-mcp-config", "--mcp-config", config,
		"--allowedTools", "mcp__apg__*", "--permission-mode", "dontAsk", "--permission-prompts", "none", "--setting-sources", "",
		"--settings", `{"disableAllHooks":true}`, "--disable-slash-commands", "--no-chrome", "--no-session-persistence",
		"--max-turns", fmt.Sprint(c.MaxTurns), "--max-budget-usd", fmt.Sprint(c.MaxCostUSD),
		"--append-system-prompt", "You are running in an APG experiment. The task repository exists only in /workspace through the apg MCP tools. Use those tools for all task actions. A successful tool check ends the task. Do not delegate or use other tools."}
	if c.Auth == "api-key" {
		args = append(args, "--bare")
	} else {
		args = append(args, "--restricted")
	}
	if c.Model != "" {
		args = append(args, "--model", c.Model)
	}
	return args
}

func Run(ctx context.Context, c Config) (Result, error) {
	res := Result{Auth: c.Auth, RequestedModel: c.Model, MaxCostUSD: c.MaxCostUSD}
	if err := Validate(c); err != nil {
		return res, err
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	versionCtx, vcancel := context.WithTimeout(runCtx, 5*time.Second)
	vcmd := exec.CommandContext(versionCtx, binary(c), "--version")
	vcmd.Env = environment(c.Auth)
	v, err := vcmd.Output()
	vcancel()
	if err != nil {
		return res, fmt.Errorf("Claude Code version check failed: %w", err)
	}
	res.Version = strings.TrimSpace(string(v))
	dir, err := os.MkdirTemp("", "apg-claude-*")
	if err != nil {
		return res, err
	}
	defer os.RemoveAll(dir)
	url, token, closeBridge, err := startBridge(runCtx, c.Tools, c.Call)
	if err != nil {
		return res, err
	}
	defer closeBridge()
	mcp := map[string]any{"mcpServers": map[string]any{"apg": map[string]any{"type": "http", "url": url, "headers": map[string]string{"Authorization": "Bearer " + token}}}}
	data, _ := json.Marshal(mcp)
	config := filepath.Join(dir, "mcp.json")
	if err := os.WriteFile(config, data, 0600); err != nil {
		return res, err
	}
	cmd := exec.CommandContext(runCtx, binary(c), arguments(c, config)...)
	cmd.Dir = dir
	cmd.Env = environment(c.Auth)
	cmd.Stdin = strings.NewReader(c.Prompt)
	// Stderr can contain credentials or organization configuration. Do not retain it.
	cmd.Stderr = io.Discard
	cmd.WaitDelay = 2 * time.Second
	configureProcess(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return res, err
	}
	if err := cmd.Start(); err != nil {
		return res, err
	}
	seenResult := false
	var streamErr error
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	for scanner.Scan() {
		var e Event
		if err := json.Unmarshal(scanner.Bytes(), &e); err != nil {
			streamErr = errors.New("invalid Claude Code JSON event")
			break
		}
		if e.Type == "system" && e.Subtype == "init" {
			res.SessionID = e.SessionID
			res.Model = e.Model
			if err := checkTools(e.Tools, c.Tools); err != nil {
				streamErr = err
				if c.Event != nil {
					_ = c.Event(e)
				}
				break
			}
		}
		if e.Type == "result" {
			if seenResult {
				streamErr = errors.New("multiple Claude Code terminal results")
				break
			}
			seenResult = true
			res.Subtype = e.Subtype
			res.Turns = e.Turns
			res.CostUSD = e.CostUSD
			var cost struct {
				Value *float64 `json:"total_cost_usd"`
			}
			_ = json.Unmarshal(scanner.Bytes(), &cost)
			res.CostReported = cost.Value != nil
			if e.SessionID != "" {
				res.SessionID = e.SessionID
			}
			if e.IsError || e.Subtype != "success" {
				streamErr = fmt.Errorf("Claude Code result: %s", e.Subtype)
			}
		}
		if c.Event != nil {
			if err := c.Event(e); err != nil {
				streamErr = err
				break
			}
		}
	}
	if err := scanner.Err(); err != nil {
		streamErr = fmt.Errorf("read Claude Code stream: %w", err)
	}
	if streamErr != nil {
		cancel()
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	if streamErr != nil {
		return res, streamErr
	}
	if waitErr != nil {
		return res, fmt.Errorf("Claude Code exited unsuccessfully (check authentication with claude auth status): %w", waitErr)
	}
	if !seenResult {
		return res, errors.New("Claude Code exited without a terminal result")
	}
	return res, nil
}

// Validate the actual advertised tools, not just the requested CLI flags.
func checkTools(actual []string, expected []Tool) error {
	allowed := map[string]bool{"EndConversation": true}
	for _, t := range expected {
		allowed["mcp__apg__"+t.Name] = true
	}
	seen := map[string]bool{}
	for _, name := range actual {
		if !allowed[name] {
			return fmt.Errorf("unexpected Claude Code tool %q; refusing experiment", name)
		}
		seen[name] = true
	}
	for _, t := range expected {
		if !seen["mcp__apg__"+t.Name] {
			return fmt.Errorf("APG MCP tool %q unavailable; check Claude Code managed MCP policy and connection", t.Name)
		}
	}
	return nil
}

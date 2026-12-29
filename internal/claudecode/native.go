package claudecode

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/tushar-patel28/agent-proving-ground/internal/sandbox"
)

const NativeImage = "apg-claude-native:dev"
const ProxyImage = "apg-egress:dev"
const LoginVolume = "apg-claude-login"

// Observation is selected native tool telemetry. Thinking blocks and raw
// initialization payloads are never included. Tool IDs correlate results.
type Observation struct {
	Kind     string `json:"kind"`
	ID       string `json:"id,omitempty"`
	ParentID string `json:"parent_tool_use_id,omitempty"`
	Name     string `json:"name,omitempty"`
	Input    string `json:"input,omitempty"`
	Output   string `json:"output,omitempty"`
	IsError  bool   `json:"is_error,omitempty"`
}

func NativeArgs(c Config, permission string) []string {
	args := []string{"claude", "-p", "--output-format", "stream-json", "--verbose", "--permission-mode", permission, "--permission-prompts", "none",
		"--no-session-persistence", "--max-turns", fmt.Sprint(c.MaxTurns), "--max-budget-usd", fmt.Sprint(c.MaxCostUSD)}
	if c.Model != "" {
		args = append(args, "--model", c.Model)
	}
	// No --tools, --bare, MCP replacement, custom system prompt, or mid-run checker.
	return args
}

// PrepareNativeLogin copies only the dedicated container login files, never
// host Keychain data, settings, hooks, or plugins. The source volume is read-only.
func PrepareNativeLogin(ctx context.Context, d *sandbox.Docker) error {
	r, err := d.Exec(ctx, "sh", "-c", `mkdir -p "$CLAUDE_CONFIG_DIR"; for f in .credentials.json .claude.json; do if [ -f "/login/$f" ]; then cp "/login/$f" "$CLAUDE_CONFIG_DIR/$f"; fi; done`)
	if err != nil || r.ExitCode != 0 {
		return errors.New("cannot initialize container login; run apg claude-login")
	}
	r, err = d.Exec(ctx, "claude", "auth", "status", "--json")
	if err != nil {
		return errors.New("cannot check container login; run apg claude-login")
	}
	var status struct {
		LoggedIn   bool   `json:"loggedIn"`
		AuthMethod string `json:"authMethod"`
	}
	if json.Unmarshal([]byte(r.Stdout), &status) != nil || !status.LoggedIn || status.AuthMethod != "claude.ai" {
		return errors.New("university login is not available in Docker; run apg claude-login in your terminal (host Keychain login is not copied)")
	}
	return nil
}

var tokenPattern = regexp.MustCompile(`sk-ant-[A-Za-z0-9_-]+`)

func safeNativeText(s string) string {
	if key := os.Getenv("ANTHROPIC_API_KEY"); key != "" {
		s = strings.ReplaceAll(s, key, "[REDACTED]")
	}
	s = tokenPattern.ReplaceAllString(s, "[REDACTED]")
	if len(s) > 8192 {
		s = s[:8192] + " [truncated]"
	}
	return s
}

func NativeRun(ctx context.Context, d *sandbox.Docker, c Config, permission string, observe func(Observation) error) (Result, error) {
	result := Result{Auth: c.Auth, RequestedModel: c.Model, MaxCostUSD: c.MaxCostUSD}
	r, err := d.Exec(ctx, "claude", "--version")
	if err != nil || r.ExitCode != 0 {
		return result, errors.New("Claude Code unavailable in native image")
	}
	result.Version = strings.TrimSpace(r.Stdout)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	reader, writer := io.Pipe()
	defer reader.Close()
	done := make(chan error, 1)
	var env []string
	if c.Auth == "api-key" {
		env = []string{"ANTHROPIC_API_KEY"}
	}
	go func() {
		err := d.Stream(runCtx, strings.NewReader(c.Prompt), writer, env, NativeArgs(c, permission)...)
		_ = writer.Close()
		done <- err
	}()
	seen := false
	var parseErr error
	scan := bufio.NewScanner(reader)
	scan.Buffer(make([]byte, 64<<10), 8<<20)
	for scan.Scan() {
		e, obs, err := decodeNative(scan.Bytes())
		if err != nil {
			parseErr = err
			break
		}
		if e.Type == "system" && e.Subtype == "init" {
			result.Model = e.Model
			result.SessionID = e.SessionID
		}
		if e.Type == "result" {
			if seen {
				parseErr = errors.New("duplicate Claude Code result")
				break
			}
			seen = true
			result.Subtype = e.Subtype
			result.Turns = e.Turns
			result.CostUSD = e.CostUSD
			var cost struct {
				Value *float64 `json:"total_cost_usd"`
			}
			_ = json.Unmarshal(scan.Bytes(), &cost)
			result.CostReported = cost.Value != nil
			if e.IsError || e.Subtype != "success" {
				parseErr = nativeResultError(e, scan.Bytes())
			}
		}
		if c.Event != nil {
			if err := c.Event(e); err != nil {
				parseErr = err
				break
			}
		}
		for _, o := range obs {
			if err := observe(o); err != nil {
				parseErr = err
				break
			}
		}
		if parseErr != nil {
			break
		}
	}
	if err := scan.Err(); err != nil {
		parseErr = errors.New("invalid or oversized Claude Code event stream")
	}
	if parseErr != nil {
		cancel()
		_ = reader.Close()
	}
	waitErr := <-done
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	if parseErr != nil {
		return result, parseErr
	}
	if waitErr != nil {
		return result, fmt.Errorf("native Claude Code exited unsuccessfully: %w", waitErr)
	}
	if !seen {
		return result, errors.New("native Claude Code exited without a terminal result")
	}
	return result, nil
}

func nativeResultError(e Event, raw []byte) error {
	var failure struct {
		Result string `json:"result"`
	}
	_ = json.Unmarshal(raw, &failure)
	detail := safeNativeText(strings.TrimSpace(failure.Result))
	if len(detail) > 512 {
		detail = detail[:512] + " [truncated]"
	}
	if detail != "" {
		return fmt.Errorf("Claude Code result: %s: %s", e.Subtype, detail)
	}
	return fmt.Errorf("Claude Code result: %s (is_error=%t)", e.Subtype, e.IsError)
}

func decodeNative(raw []byte) (Event, []Observation, error) {
	var e Event
	if err := json.Unmarshal(raw, &e); err != nil || e.Type == "" {
		return e, nil, errors.New("invalid native Claude Code event")
	}
	var envelope struct {
		ParentID string `json:"parent_tool_use_id"`
		Message  struct {
			Content []struct {
				Type      string          `json:"type"`
				ID        string          `json:"id"`
				Name      string          `json:"name"`
				Input     json.RawMessage `json:"input"`
				ToolUseID string          `json:"tool_use_id"`
				Content   json.RawMessage `json:"content"`
				IsError   bool            `json:"is_error"`
			} `json:"content"`
		} `json:"message"`
	}
	// Some message kinds have different content shapes; only tool blocks matter.
	_ = json.Unmarshal(raw, &envelope)
	var observations []Observation
	for _, b := range envelope.Message.Content {
		switch b.Type {
		case "tool_use":
			observations = append(observations, Observation{Kind: "tool_use", ID: b.ID, ParentID: envelope.ParentID, Name: b.Name, Input: safeNativeText(string(b.Input))})
		case "tool_result":
			observations = append(observations, Observation{Kind: "tool_result", ID: b.ToolUseID, ParentID: envelope.ParentID, Output: safeNativeText(string(b.Content)), IsError: b.IsError})
		}
	}
	return e, observations, nil
}

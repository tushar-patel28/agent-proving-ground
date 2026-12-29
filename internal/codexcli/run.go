package codexcli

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

const Image = "apg-codex-native:dev"
const ProxyImage = "apg-codex-egress:dev"
const LoginVolume = "apg-codex-login"

type Config struct {
	Model, Prompt, Auth string
	Event               func(Event) error
}

// Event contains only fields APG can safely identify from Codex's JSONL.
// Reasoning and raw MCP payloads are deliberately excluded.
type Event struct {
	Type     string `json:"type"`
	ID       string `json:"id,omitempty"`
	ThreadID string `json:"thread_id,omitempty"`
	ItemType string `json:"item_type,omitempty"`
	Status   string `json:"status,omitempty"`
	Text     string `json:"text,omitempty"`
}

type Observation struct {
	Kind    string `json:"kind"`
	ID      string `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	Input   string `json:"input,omitempty"`
	Output  string `json:"output,omitempty"`
	IsError bool   `json:"is_error,omitempty"`
}

type Result struct {
	Version, SessionID, Subtype string
	Turns                       int
	InputTokens, OutputTokens   int64
	TokensReported              bool
}

func Args(c Config) []string {
	args := []string{"codex", "exec", "--json", "--sandbox", "danger-full-access", "--ephemeral", "--ignore-user-config", "--ignore-rules"}
	if c.Model != "" {
		args = append(args, "--model", c.Model)
	}
	return append(args, "-")
}

var keyPattern = regexp.MustCompile(`sk-[A-Za-z0-9_-]{12,}`)
var jwtPattern = regexp.MustCompile(`eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`)
var authFieldPattern = regexp.MustCompile(`(?i)("(?:access_token|refresh_token|id_token|api_key|token)"\s*:\s*")[^"]+(")`)
var longTokenPattern = regexp.MustCompile(`[A-Za-z0-9_-]{80,}`)

func safeText(s string) string {
	if key := os.Getenv("OPENAI_API_KEY"); key != "" {
		s = strings.ReplaceAll(s, key, "[REDACTED]")
	}
	s = keyPattern.ReplaceAllString(s, "[REDACTED]")
	s = authFieldPattern.ReplaceAllString(s, "${1}[REDACTED]${2}")
	s = jwtPattern.ReplaceAllString(s, "[REDACTED]")
	s = longTokenPattern.ReplaceAllString(s, "[REDACTED]")
	if len(s) > 8192 {
		return s[:8192] + " [truncated]"
	}
	return s
}

// Decode records only CLI-reported items. A file_change item reports paths,
// not a diff; APG obtains the actual patch from its frozen workspace.
func Decode(raw []byte) (Event, *Observation, error) {
	var item struct {
		ID               string                        `json:"id"`
		Type             string                        `json:"type"`
		Status           string                        `json:"status"`
		Command          string                        `json:"command"`
		AggregatedOutput string                        `json:"aggregated_output"`
		ExitCode         *int                          `json:"exit_code"`
		Changes          []struct{ Path, Kind string } `json:"changes"`
		Server, Tool     string
		Text             string `json:"text"`
	}
	var wire struct {
		Type     string          `json:"type"`
		ThreadID string          `json:"thread_id"`
		Item     json.RawMessage `json:"item"`
		Error    struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil || wire.Type == "" {
		return Event{}, nil, errors.New("invalid Codex JSONL event")
	}
	e := Event{Type: wire.Type, ThreadID: wire.ThreadID}
	if len(wire.Item) == 0 {
		if wire.Type == "error" {
			e.Text = safeText(wire.Message)
		}
		if wire.Type == "turn.failed" {
			e.Text = safeText(wire.Error.Message)
		}
		return e, nil, nil
	}
	if err := json.Unmarshal(wire.Item, &item); err != nil || item.ID == "" || item.Type == "" {
		return Event{}, nil, errors.New("invalid Codex item event")
	}
	e.ID, e.ItemType, e.Status = item.ID, item.Type, item.Status
	if item.Type == "agent_message" && wire.Type == "item.completed" {
		e.Text = safeText(item.Text)
	}
	if wire.Type != "item.started" && wire.Type != "item.completed" {
		return e, nil, nil
	}
	var obs *Observation
	switch item.Type {
	case "command_execution":
		obs = &Observation{ID: item.ID, Name: "command_execution", Input: safeText(item.Command)}
		if wire.Type == "item.completed" {
			obs.Output = safeText(item.AggregatedOutput)
			obs.IsError = item.Status != "completed" || item.ExitCode == nil || *item.ExitCode != 0
		}
	case "file_change":
		var paths []string
		for _, change := range item.Changes {
			paths = append(paths, change.Kind+":"+change.Path)
		}
		obs = &Observation{ID: item.ID, Name: "file_change", Input: safeText(strings.Join(paths, ", ")), IsError: item.Status == "failed"}
	case "mcp_tool_call", "web_search", "tool_call":
		obs = &Observation{ID: item.ID, Name: item.Type}
		if item.Type == "mcp_tool_call" {
			obs.Input = safeText(item.Server + "/" + item.Tool)
		}
		if item.Type == "tool_call" {
			obs.Input = safeText(item.Tool)
		}
		obs.IsError = item.Status == "failed"
	}
	if obs != nil {
		if wire.Type == "item.started" {
			obs.Kind = "tool_use"
		} else {
			obs.Kind = "tool_result"
		}
	}
	return e, obs, nil
}

func Run(ctx context.Context, d *sandbox.Docker, c Config, observe func(Observation) error) (Result, error) {
	result := Result{}
	r, err := d.Exec(ctx, "codex", "--version")
	if err != nil || r.ExitCode != 0 {
		return result, errors.New("Codex CLI unavailable in native image")
	}
	result.Version = strings.TrimSpace(r.Stdout)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	reader, writer := io.Pipe()
	defer reader.Close()
	done := make(chan error, 1)
	var env []string
	if c.Auth == "api-key" {
		env = []string{"OPENAI_API_KEY"}
	}
	go func() {
		err := d.Stream(runCtx, strings.NewReader(c.Prompt), writer, env, Args(c)...)
		_ = writer.Close()
		done <- err
	}()
	scan := bufio.NewScanner(reader)
	scan.Buffer(make([]byte, 64<<10), 8<<20)
	seen := false
	var parseErr error
	for scan.Scan() {
		e, obs, err := Decode(scan.Bytes())
		if err != nil {
			parseErr = err
			break
		}
		if e.Type == "thread.started" {
			result.SessionID = e.ThreadID
		}
		if e.Type == "turn.completed" {
			result.Turns++
			seen = true
			result.Subtype = "success"
			var completed struct {
				Usage *struct {
					InputTokens  int64 `json:"input_tokens"`
					OutputTokens int64 `json:"output_tokens"`
				} `json:"usage"`
			}
			if json.Unmarshal(scan.Bytes(), &completed) == nil && completed.Usage != nil {
				result.InputTokens += completed.Usage.InputTokens
				result.OutputTokens += completed.Usage.OutputTokens
				result.TokensReported = true
			}
		}
		if e.Type == "turn.failed" || e.Type == "error" {
			parseErr = fmt.Errorf("Codex CLI %s: %s", e.Type, e.Text)
		}
		if c.Event != nil {
			if err := c.Event(e); err != nil {
				parseErr = err
			}
		}
		if obs != nil {
			if err := observe(*obs); err != nil {
				parseErr = err
			}
		}
		if parseErr != nil {
			break
		}
	}
	if scan.Err() != nil {
		parseErr = errors.New("invalid or oversized Codex event stream")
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
		return result, fmt.Errorf("Codex CLI exited unsuccessfully: %w", waitErr)
	}
	if !seen {
		return result, errors.New("Codex CLI exited without a completed turn")
	}
	return result, nil
}

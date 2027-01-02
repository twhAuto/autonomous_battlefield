package runner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
)

type claudeResultCase struct {
	name, output       string
	accepted, reported bool
	category           string
}

func TestClaudeResults(t *testing.T) {
	for _, tc := range []claudeResultCase{
		{"success", `{"type":"result","subtype":"success","usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":20,"cache_creation_input_tokens":3}}`, true, true, ""},
		{"missing usage", `{"type":"result","subtype":"success"}`, true, false, ""},
		{"zero usage", `{"type":"result","subtype":"success","usage":{"input_tokens":0,"output_tokens":0}}`, true, true, ""},
		{"negative usage", `{"type":"result","subtype":"success","usage":{"input_tokens":-1,"output_tokens":0}}`, true, false, ""},
		{"denied", `{"type":"result","subtype":"success","permission_denials":[{"tool_name":"test"}]}`, false, false, "cli_permission"},
		{"error", `{"type":"result","subtype":"success","is_error":true}`, false, false, "cli"},
		{"error message", `{"type":"result","subtype":"success","is_error":true,"result":"API Error: 500 overloaded"}`, false, false, "cli"},
		{"usage limit", `{"type":"result","subtype":"success","is_error":true,"result":"Claude AI usage limit reached|1793050000"}`, false, false, ErrorCategoryProviderRateLimited},
		{"rate limit", `{"type":"result","subtype":"success","is_error":true,"result":"API Error: 429 rate_limit_error"}`, false, false, ErrorCategoryProviderRateLimited},
		{"answer text ignored", `{"type":"result","subtype":"success","result":"I hit a usage limit in my plan","usage":{"input_tokens":1,"output_tokens":1}}`, true, true, ""},
		{"turn limit", `{"type":"result","subtype":"error_max_turns"}`, false, false, "cli"},
		{"missing", "diagnostic\n{}", false, false, "cli"},
		{"assistant text", `{"type":"assistant","subtype":"success"}`, false, false, "cli"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertClaudeResult(t, tc)
		})
	}
}

func assertClaudeResult(t *testing.T, tc claudeResultCase) {
	t.Helper()
	result, err := claudeResult([]byte(tc.output))
	if result.Accepted != tc.accepted || (err == nil) != tc.accepted || result.Usage.TokensReported != tc.reported || result.ErrorCategory != tc.category {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if result.Usage.CLIInvocations != 1 || result.Usage.Scope != "cli_session" {
		t.Fatal(result.Usage)
	}
	if tc.name == "success" && (result.Usage.InputTokens != 33 || result.Usage.OutputTokens != 5 || result.Usage.CachedInputTokens == nil || *result.Usage.CachedInputTokens != 20 ||
		result.Usage.CacheWriteInputTokens == nil || *result.Usage.CacheWriteInputTokens != 3) {
		t.Fatal(result.Usage)
	}
}

func TestClaudeResultRecordsResolvedModel(t *testing.T) {
	for _, tc := range []struct{ name, modelUsage, want string }{
		{"single model", `{"claude-opus-5-5":{"inputTokens":10,"outputTokens":5}}`, "claude-opus-5-5"},
		{"most output wins", `{"claude-haiku-5-5":{"inputTokens":900,"outputTokens":4},"claude-opus-5-5":{"inputTokens":10,"outputTokens":50}}`, "claude-opus-5-5"},
		{"equal output, most input wins", `{"claude-haiku-5-5":{"inputTokens":9,"outputTokens":5},"claude-opus-5-5":{"inputTokens":10,"outputTokens":5}}`, "claude-opus-5-5"},
		{"full tie, first in sort order", `{"claude-sonnet-5-5":{"inputTokens":1,"outputTokens":1},"claude-opus-5-5":{"inputTokens":1,"outputTokens":1}}`, "claude-opus-5-5"},
		{"malformed ID", `{"bad model!":{"inputTokens":1,"outputTokens":1}}`, ""},
		{"empty", `{}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, _ := claudeResult([]byte(`{"type":"result","subtype":"success","modelUsage":` + tc.modelUsage + `}`))
			if got := agents.ResolvedModel(result.ProviderData); got != tc.want {
				t.Fatalf("resolved model %q, want %q (metadata %v)", got, tc.want, result.ProviderData)
			}
		})
	}
	// A failed session still reports the model it ran.
	result, err := claudeResult([]byte(`{"type":"result","subtype":"success","is_error":true,"result":"API Error: 500","modelUsage":{"claude-opus-5":{"outputTokens":3}}}`))
	if err == nil || agents.ResolvedModel(result.ProviderData) != "claude-opus-5" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	// Without modelUsage nothing is recorded.
	if result, _ := claudeResult([]byte(`{"type":"result","subtype":"success"}`)); result.ProviderData != nil {
		t.Fatal(result.ProviderData)
	}
}

type claudeExecutor struct {
	t          *testing.T
	configPath string
	fail       bool
}

func (e *claudeExecutor) Run(_ context.Context, name string, args, environment []string, directory string) ([]byte, error) {
	e.t.Helper()
	flags := e.requireArguments(name, args, environment)
	e.configPath = flags["--mcp-config"]
	e.requireMCPConfig()
	if e.fail {
		return []byte(`{"type":"result","subtype":"success"}`), errors.New("exit")
	}
	return []byte(`{"type":"result","subtype":"success"}`), nil
}

func (e *claudeExecutor) requireArguments(name string, args, environment []string) map[string]string {
	e.t.Helper()
	if name != "claude" {
		e.t.Fatal(name)
	}
	flags := map[string]string{}
	for i := 0; i < len(args)-1; i++ {
		flags[args[i]] = args[i+1]
	}
	for key, value := range map[string]string{"--tools": "", "--model": "sonnet", "--permission-mode": "dontAsk", "--setting-sources": "", "--output-format": "json"} {
		if got, ok := flags[key]; !ok || got != value {
			e.t.Fatalf("flag %s=%q", key, got)
		}
	}
	for _, key := range []string{"--restricted", "--strict-mcp-config", "--disable-slash-commands", "--no-session-persistence"} {
		if _, ok := flags[key]; !ok {
			e.t.Fatal(key)
		}
	}
	if strings.Contains(strings.Join(args, " "), "secret-capability") || strings.Contains(strings.Join(environment, " "), "private-api-key") {
		e.t.Fatal("secret leaked")
	}
	if !strings.Contains(flags["--allowedTools"], "mcp__battlefield__submit_answer") {
		e.t.Fatal(flags)
	}
	return flags
}

func (e *claudeExecutor) requireMCPConfig() {
	e.t.Helper()
	data, err := os.ReadFile(e.configPath)
	if err != nil {
		e.t.Fatal(err)
	}
	var config map[string]any
	if json.Unmarshal(data, &config) != nil || !strings.Contains(string(data), "Bearer secret-capability") {
		e.t.Fatal("missing MCP capability")
	}
	info, _ := os.Stat(e.configPath)
	if info.Mode().Perm() != 0o600 {
		e.t.Fatal(info.Mode())
	}
}

func TestClaudeRunnerIsolationAndCleanup(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "private-api-key")
	for _, fail := range []bool{false, true} {
		executor := &claudeExecutor{t: t, fail: fail}
		result, err := (CLIRunner{Provider: "claude-cli", Model: "sonnet", Executor: executor}).Run(
			context.Background(),
			agents.Session{Task: testTask(), MCPURL: "http://localhost/mcp", CapabilityToken: "secret-capability"},
		)
		if (err != nil) != fail || result.Accepted == fail {
			t.Fatalf("%+v %v", result, err)
		}
		if _, err := os.Stat(executor.configPath); !os.IsNotExist(err) {
			t.Fatalf("temporary MCP configuration remains: %v", err)
		}
	}
	if _, err := claudeArguments(t.TempDir()+"/missing", "prompt", "sonnet", testSession(agents.ModelProfile{})); err == nil {
		t.Fatal("expected write failure")
	}
}

func TestClaudeAllowsOnlyTheTaskTools(t *testing.T) {
	args, err := claudeArguments(t.TempDir(), "prompt", "sonnet", testSession(agents.ModelProfile{}))
	if err != nil {
		t.Fatal(err)
	}
	for i, arg := range args {
		if arg == "--allowedTools" {
			if args[i+1] != "mcp__battlefield__read_job,mcp__battlefield__submit_answer,mcp__battlefield__look_up" {
				t.Fatal(args[i+1])
			}
			return
		}
	}
	t.Fatal("no tool allowlist")
}

func TestClaudePrettyJSONAndSeparatedDiagnostics(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	script := "#!/bin/sh\nprintf 'diagnostic without newline' >&2\nprintf '{\\n  \"type\": \"result\",\\n  \"subtype\": \"success\"\\n}\\n'\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	output, err := (OSCommandExecutor{}).Run(context.Background(), "claude", nil, os.Environ(), bin)
	if err != nil {
		t.Fatal(err)
	}
	result, err := claudeResult(output)
	if err != nil || !result.Accepted || strings.Contains(string(output), "diagnostic") {
		t.Fatalf("result=%+v error=%v output=%s", result, err, output)
	}
}

// Checks that a token opens only the tools of its own task's type, for its own task.

package toolserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/capability"
)

const secret = "signing-secret"

type toolInput struct {
	RequestID string `json:"requestId"`
}

type toolOutput struct {
	RequestID string `json:"requestId"`
}

// toolsNamed serves one tool that answers with the task it was called for.
func toolsNamed(name string) func() *mcp.Server {
	return func() *mcp.Server {
		server := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil)
		mcp.AddTool(server, &mcp.Tool{Name: name}, func(ctx context.Context, _ *mcp.CallToolRequest, input toolInput) (*mcp.CallToolResult, toolOutput, error) {
			return nil, toolOutput{RequestID: RequestID(ctx)}, Authorize(ctx, input.RequestID)
		})
		return server
	}
}

func testHandler() http.Handler {
	return Handler(Config{Secret: secret, AllowedOrigins: []string{" https://game.example "}, Tools: map[string]func() *mcp.Server{
		"answer": toolsNamed("submit_answer"),
		"write":  toolsNamed("submit_text"),
	}})
}

func mint(t *testing.T, secret, taskType string, expiresAt time.Time) string {
	t.Helper()
	token, err := capability.Mint(secret, capability.Grant{TaskType: taskType, RequestID: "request"}, expiresAt)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// call sends one MCP request with the headers and returns the status and the body.
func call(headers map[string]string, message string) (int, string) {
	request := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(message))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response := httptest.NewRecorder()
	testHandler().ServeHTTP(response, request)
	return response.Code, response.Body.String()
}

const listTools = `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`

func callTool(name, requestID string) string {
	return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":{"requestId":"` + requestID + `"}}}`
}

func TestATokenOpensOnlyTheToolsOfItsType(t *testing.T) {
	for taskType, tools := range map[string]struct{ own, foreign string }{
		"answer": {"submit_answer", "submit_text"},
		"write":  {"submit_text", "submit_answer"},
	} {
		headers := map[string]string{"Authorization": "Bearer " + mint(t, secret, taskType, time.Now().Add(time.Minute))}
		if status, body := call(headers, listTools); status != http.StatusOK || !strings.Contains(body, tools.own) || strings.Contains(body, tools.foreign) {
			t.Errorf("%s lists %d %s", taskType, status, body)
		}
		if _, body := call(headers, callTool(tools.own, "request")); !strings.Contains(body, `"structuredContent":{"requestId":"request"}`) {
			t.Errorf("%s: own tool refused: %s", taskType, body)
		}
		if _, body := call(headers, callTool(tools.foreign, "request")); !strings.Contains(body, "unknown tool") {
			t.Errorf("%s: foreign tool answered: %s", taskType, body)
		}
		if _, body := call(headers, callTool(tools.own, "another")); !strings.Contains(body, "outside this capability scope") {
			t.Errorf("%s: another task's request answered: %s", taskType, body)
		}
	}
}

func TestHandlerRefusesOtherCallers(t *testing.T) {
	valid := "Bearer " + mint(t, secret, "answer", time.Now().Add(time.Minute))
	for name, tc := range map[string]struct {
		headers map[string]string
		status  int
	}{
		"allowed origin":    {map[string]string{"Authorization": valid, "Origin": "https://game.example"}, http.StatusOK},
		"foreign origin":    {map[string]string{"Authorization": valid, "Origin": "https://elsewhere.example"}, http.StatusForbidden},
		"no token":          {nil, http.StatusUnauthorized},
		"no bearer prefix":  {map[string]string{"Authorization": strings.TrimPrefix(valid, "Bearer ")}, http.StatusUnauthorized},
		"not a token":       {map[string]string{"Authorization": "Bearer token"}, http.StatusUnauthorized},
		"expired":           {map[string]string{"Authorization": "Bearer " + mint(t, secret, "answer", time.Now())}, http.StatusUnauthorized},
		"other secret":      {map[string]string{"Authorization": "Bearer " + mint(t, "worker-secret", "answer", time.Now().Add(time.Minute))}, http.StatusUnauthorized},
		"unknown task type": {map[string]string{"Authorization": "Bearer " + mint(t, secret, "shell", time.Now().Add(time.Minute))}, http.StatusUnauthorized},
	} {
		if status, body := call(tc.headers, listTools); status != tc.status {
			t.Errorf("%s: status %d, want %d: %s", name, status, tc.status, body)
		}
	}
}

func TestAuthorizeNeedsTheTasksOwnID(t *testing.T) {
	ctx := ContextWithRequest(context.Background(), "request")
	if RequestID(ctx) != "request" || Authorize(ctx, "request") != nil {
		t.Fatal("own task refused")
	}
	if Authorize(ctx, "another") == nil || Authorize(context.Background(), "") == nil || RequestID(context.Background()) != "" {
		t.Fatal("a call outside its task was allowed")
	}
}

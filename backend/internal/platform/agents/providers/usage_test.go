package providers

import (
	"context"
	"net/http"
	"reflect"
	"testing"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents"
)

func TestProviderUsageSubsetsAndMissingUsage(t *testing.T) {
	cached, written, reasoning := int64(20), int64(7), int64(4)
	want := agents.Usage{TokensReported: true, Requests: 1, InputTokens: 30, OutputTokens: 10, CachedInputTokens: &cached, ReasoningOutputTokens: &reasoning}
	withWrites := want
	withWrites.CacheWriteInputTokens = &written
	for _, test := range []struct {
		name    string
		payload string
		adapter func(*http.Client) agents.TurnProvider
		want    agents.Usage
	}{
		{"openai", `{"output":[],"usage":{"input_tokens":30,"output_tokens":10,"input_tokens_details":{"cached_tokens":20,"cache_write_tokens":7},` +
			`"output_tokens_details":{"reasoning_tokens":4}}}`,
			func(client *http.Client) agents.TurnProvider { return &OpenAI{Client: client} }, withWrites},
		// Gemini does not report cache writes.
		{"gemini", `{"candidates":[],"usageMetadata":{"promptTokenCount":30,"candidatesTokenCount":6,"cachedContentTokenCount":20,"thoughtsTokenCount":4}}`,
			func(client *http.Client) agents.TurnProvider { return &Gemini{Client: client} }, want},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := test.adapter(clientWith(http.StatusOK, test.payload, nil)).NextTurn(context.Background(), agents.ModelTurnRequest{})
			if err != nil || !reflect.DeepEqual(result.Usage, test.want) {
				t.Fatalf("usage %+v, error %v", result.Usage, err)
			}
			result, err = test.adapter(clientWith(http.StatusOK, `{}`, nil)).NextTurn(context.Background(), agents.ModelTurnRequest{})
			if err != nil || !reflect.DeepEqual(result.Usage, agents.Usage{Requests: 1}) {
				t.Fatalf("usage fabricated: %+v, error %v", result.Usage, err)
			}
		})
	}
}

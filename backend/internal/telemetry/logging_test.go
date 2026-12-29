// Checks the game's log messages through the real log handler.

package telemetry

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/observability/logging"
)

func TestLogMessagesReadWellAndKeepPrivateFieldsOut(t *testing.T) {
	cases := []struct {
		event string
		attrs []any
		want  []string
	}{
		{
			"database_connect_retry",
			[]any{"attempt", 3, "retry_in", time.Second, "error", errors.New("connection refused")},
			[]string{"Database connection failed; retrying", "attempt: 3", "retry in: 1s", "error: connection refused"},
		},
		{"battle_claimed", []any{"battle_id", "castle-42", "attempt", 1}, []string{"Battle claimed; starting simulation", "battle: castle-42", "worker: engine-1", "attempt: 1"}},
		{
			"battle_progress",
			[]any{"battle_id", "castle-42", "current_tick", 120, "requested_ticks", 600, "elapsed_ms", 94000},
			[]string{"Battle simulation progressing", "tick: 120", "requested ticks: 600", "elapsed (ms): 94000"},
		},
		{"decision_window_waiting", []any{"target_tick", 120, "pending_count", 2}, []string{"Waiting for faction decisions", "pending factions: 2", "target tick: 120"}},
		{
			"decision_resolved",
			[]any{"faction_id", "blue", "decision_status", "fallback", "error_category", "timeout", "fallback_source", "previous_plan"},
			[]string{"faction: blue", "decision status: fallback", "cause: timeout", "fallback: previous_plan"},
		},
		{"battle_completed", []any{"ticks_run", 600, "winner_faction_id", nil}, []string{"Battle completed", "ticks completed: 600"}},
		{"new_operational_event", []any{"reason", "", "prompt", "PRIVATE-PROMPT", "observation", "PRIVATE-OBSERVATION"}, []string{"New operational event"}},
	}
	for _, tc := range cases {
		t.Run(tc.event, func(t *testing.T) {
			var output bytes.Buffer
			logger := slog.New(logging.NewHandler(slog.NewJSONHandler(&output, nil), LogMessages)).With("service", "engine", "worker_id", "engine-1")
			logger.Info(tc.event, tc.attrs...)
			var row map[string]any
			if err := json.Unmarshal(output.Bytes(), &row); err != nil {
				t.Fatal(err)
			}
			if row["event"] != tc.event || row["service"] != "engine" {
				t.Fatal(row)
			}
			checkReadableMessage(t, row["msg"].(string), append(tc.want, "[engine]"))
		})
	}
}

// checkReadableMessage requires every wanted fragment and no private fields, nil
// values or empty winner in a readable log message.
func checkReadableMessage(t *testing.T, msg string, want []string) {
	t.Helper()
	for _, fragment := range want {
		if !strings.Contains(msg, fragment) {
			t.Fatalf("%q missing %q", msg, fragment)
		}
	}
	for _, forbidden := range []string{"PRIVATE-", "<nil>", "winner:"} {
		if strings.Contains(msg, forbidden) {
			t.Fatal(msg)
		}
	}
}

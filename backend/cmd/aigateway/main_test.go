// Checks the AI gateway's start and stop, its probes with and without a database, its request
// metrics, and that task notifications survive a lost connection.

package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/config"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/tasks"
)

func TestRunRejectsInvalidDatabaseConnection(t *testing.T) {
	configuration := config.AIGatewayConfig{
		Database: config.Database{URL: "://bad", ConnectTimeout: time.Millisecond, MaxConnections: 1},
		Gateway:  config.Gateway{CapabilitySecret: "secret", Address: ":8084"},
	}
	if err := run(context.Background(), configuration); err == nil {
		t.Fatal("invalid database accepted")
	}
}

func TestRunReportsTracingConfigurationErrors(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:1")
	t.Setenv("OTEL_TRACES_SAMPLER_ARG", "2")
	if err := run(context.Background(), config.AIGatewayConfig{}); err == nil || !strings.Contains(err.Error(), "configure tracing") {
		t.Fatalf("error = %v", err)
	}
}

// gatewayConfig serves on a free local port and points at a closed database port.
func gatewayConfig(t *testing.T) config.AIGatewayConfig {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return config.AIGatewayConfig{
		Database: config.Database{URL: "postgres://battlefield@127.0.0.1:1/battlefield?sslmode=disable", MaxConnections: 1, ConnectTimeout: 10 * time.Millisecond},
		Gateway:  config.Gateway{CapabilitySecret: strings.Repeat("c", 32), APIAgentSecrets: []string{strings.Repeat("a", 32)}, Address: listener.Addr().String()},
	}
}

// start runs the gateway and returns a function that stops it and checks that it stopped cleanly.
func start(t *testing.T, configuration config.AIGatewayConfig) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() { stopped <- run(ctx, configuration) }()
	return func() {
		t.Helper()
		cancel()
		select {
		case err := <-stopped:
			if err != nil {
				t.Fatalf("gateway stopped with %v, want a clean shutdown", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the gateway did not stop")
		}
	}
}

// waitFor asks for a path until it answers with the status, and returns the body.
func waitFor(t *testing.T, address, path string, status int) string {
	t.Helper()
	got := 0
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		response, err := http.Get("http://" + address + path)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if got = response.StatusCode; got == status {
			return string(body)
		}
	}
	t.Fatalf("%s answered %d, want %d", path, got, status)
	return ""
}

// A restart cannot bring the database back, so liveness must not depend on it.
func TestTheGatewayIsLiveButNotReadyWithoutItsDatabase(t *testing.T) {
	configuration := gatewayConfig(t)
	stop := start(t, configuration)
	for path, want := range map[string]int{
		"/livez": http.StatusOK, "/metrics": http.StatusOK, "/readyz": http.StatusServiceUnavailable,
		"/internal/agent/enabled": http.StatusServiceUnavailable, "/mcp": http.StatusServiceUnavailable,
	} {
		waitFor(t, configuration.Gateway.Address, path, want)
	}
	stop()
}

func TestRunStopsWhenItsListenerFails(t *testing.T) {
	configuration := gatewayConfig(t)
	configuration.Gateway.Address = "bad address"
	if err := run(context.Background(), configuration); err == nil || !strings.Contains(err.Error(), "serve:") {
		t.Fatalf("error = %v, want the listener failure", err)
	}
}

func databaseURL(t *testing.T) string {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	return url
}

func TestRunServesAndMeasuresRequestsUntilCancelled(t *testing.T) {
	configuration := gatewayConfig(t)
	configuration.Database = config.Database{URL: databaseURL(t), MaxConnections: 2, ConnectTimeout: 5 * time.Second}
	stop := start(t, configuration)
	address := configuration.Gateway.Address
	waitFor(t, address, "/readyz", http.StatusOK)
	waitFor(t, address, "/internal/agent/enabled", http.StatusUnauthorized)
	waitFor(t, address, "/mcp", http.StatusUnauthorized)
	measured := waitFor(t, address, "/metrics", http.StatusOK)
	for _, route := range []string{"GET /internal/agent/enabled", "/mcp"} {
		if series := `battlefield_http_server_requests_total{code="401",method="GET",route="` + route + `"}`; !strings.Contains(measured, series) {
			t.Errorf("metrics lack %s", series)
		}
	}
	if strings.Contains(measured, "readyz") {
		t.Error("probes are measured")
	}
	stop()
}

func TestRunStopsWhenTheDispatcherCannotBeBuilt(t *testing.T) {
	configuration := gatewayConfig(t)
	configuration.Database = config.Database{URL: databaseURL(t), MaxConnections: 2, ConnectTimeout: 5 * time.Second}
	configuration.Gateway.APIAgentSecrets = nil
	if err := run(context.Background(), configuration); err == nil || !strings.Contains(err.Error(), "initialize:") {
		t.Fatalf("error = %v, want the dispatcher failure", err)
	}
}

func TestTaskNotificationsSurviveALostConnection(t *testing.T) {
	settings, err := pgxpool.ParseConfig(databaseURL(t))
	if err != nil {
		t.Fatal(err)
	}
	settings.ConnConfig.RuntimeParams["application_name"] = "gateway-listener-test"
	db, err := pgxpool.NewWithConfig(t.Context(), settings)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	notified := make(chan struct{}, 1)
	go listenForTasks(ctx, db, func() {
		select {
		case notified <- struct{}{}:
		default:
		}
	})
	// The listener may not be connected yet, so the notification is sent until it arrives.
	expectNotification := func() {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
			if _, err := db.Exec(ctx, "SELECT pg_notify($1, '')", tasks.ReadyChannel); err != nil {
				t.Fatal(err)
			}
			select {
			case <-notified:
				return
			case <-time.After(50 * time.Millisecond):
			}
		}
		t.Fatal("no notification arrived")
	}
	expectNotification()
	first := waitForListener(t, db, 0)
	var ended bool
	if err := db.QueryRow(ctx, "SELECT pg_terminate_backend($1)", first).Scan(&ended); err != nil || !ended {
		t.Fatalf("the listener connection was not ended: %v", err)
	}
	waitForListener(t, db, first)
	// What arrived before came through the connection that is gone.
	select {
	case <-notified:
	default:
	}
	expectNotification()
}

// waitForListener returns the server process of the connection that listens for tasks, once
// it is another one than previous.
func waitForListener(t *testing.T, db *pgxpool.Pool, previous int) int {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		var process int
		if err := db.QueryRow(t.Context(), `SELECT coalesce(max(pid), 0) FROM pg_stat_activity
			WHERE application_name = 'gateway-listener-test' AND query LIKE 'LISTEN%' AND pid <> $1`, previous).Scan(&process); err != nil {
			t.Fatal(err)
		}
		if process != 0 {
			return process
		}
	}
	t.Fatal("no connection listens for tasks")
	return 0
}

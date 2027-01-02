// Starts the AI gateway: the MCP tool server and the agent dispatch API, with restricted
// repositories, database wakeup notifications, lifecycle probes and metrics.

package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twhAuto/autonomous_battlefield/backend/cmd/internal/startup"
	"github.com/twhAuto/autonomous_battlefield/backend/cmd/internal/startup/database"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/ai/mcpserver"
	battlerepo "github.com/twhAuto/autonomous_battlefield/backend/internal/battle/repo"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/config"
	generationrepo "github.com/twhAuto/autonomous_battlefield/backend/internal/generation/repo"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/dispatch"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/agents/tasks"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/httpapi"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/observability/logging"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/observability/metrics"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/observability/tracing"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/platform/postgres"
	"github.com/twhAuto/autonomous_battlefield/backend/internal/telemetry"
)

func main() {
	slog.SetDefault(logging.New("ai-gateway", telemetry.LogMessages))
	os.Exit(startup.Command[config.AIGatewayConfig]{Name: "ai_gateway", Load: config.LoadAIGateway, Run: run}.Main(os.Args[1:]))
}

// shutdownTimeout bounds finishing the requests in progress when the process stops.
const shutdownTimeout = 10 * time.Second

// run serves the MCP tools and agent dispatch API until shutdownSignal is cancelled. Probes
// answer from the start; the application is activated once the database is reachable.
func run(shutdownSignal context.Context, configuration config.AIGatewayConfig) error {
	ctx, cancel := context.WithCancel(shutdownSignal)
	defer cancel()
	stopTracing, err := startup.Tracing(ctx, "battlefield-ai-gateway")
	if err != nil {
		return err
	}
	defer stopTracing()
	lifecycle := httpapi.NewLifecycleHandler(metrics.Handler())
	server := &http.Server{
		Addr:              configuration.Gateway.Address,
		Handler:           lifecycle,
		ReadHeaderTimeout: 2 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       30 * time.Second,
		ErrorLog:          slog.NewLogLogger(slog.Default().Handler(), slog.LevelError),
	}
	slog.Info("ai_gateway_health_listening", "address", server.Addr)
	serverErrors := startup.Serve(server, cancel)

	db, err := database.Connect(ctx, configuration.Database)
	if err != nil {
		return startup.AbortStart(server, lifecycle, serverErrors, shutdownSignal, shutdownTimeout, err)
	}
	defer db.Close()
	slog.Info("database_connected")
	repository := battlerepo.NewPostgres(db)
	dispatcher, err := dispatch.New(dispatch.Config{
		CapabilitySecret: configuration.Gateway.CapabilitySecret,
		Placements: []dispatch.Placement{
			{Runtime: "api", Secrets: configuration.Gateway.APIAgentSecrets},
			{Runtime: "cli", Secrets: configuration.Gateway.CLIAgentSecrets},
		},
		Enabled: repository.AgentEnabled,
		Tasks:   tasks.NewStore(db),
	})
	if err != nil {
		return startup.AbortStart(server, lifecycle, serverErrors, shutdownSignal, shutdownTimeout, err)
	}
	go listenForTasks(ctx, db, dispatcher.NotifyTaskReady)
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcpserver.New(repository, configuration.Gateway.CapabilitySecret, configuration.Gateway.AllowedOrigins).
		WithDrafts(generationrepo.NewPostgres(db)).Handler())
	dispatcher.RegisterRoutes(mux)
	lifecycle.Activate(tracing.HTTPHandler("battlefield-ai-gateway.http", httpapi.MeasureRequests(mux)), db, nil)
	slog.Info("ai_gateway_ready", "address", server.Addr)

	<-ctx.Done()
	lifecycle.BeginShutdown()
	shutdown, cancelShutdown := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelShutdown()
	if err := server.Shutdown(shutdown); err != nil {
		return fmt.Errorf("shutdown AI gateway: %w", err)
	}
	if err := <-serverErrors; err != nil {
		return fmt.Errorf("serve AI gateway: %w", err)
	}
	return nil
}

// reconnectDelay is the pause before listenForTasks opens a lost connection again.
const reconnectDelay = time.Second

// listenForTasks calls notify for each stored task until ctx is cancelled. Losing the
// database does not stop the process: until the connection is back, a worker finds new
// tasks with its next claim.
func listenForTasks(ctx context.Context, db *pgxpool.Pool, notify func()) {
	for ctx.Err() == nil {
		err := postgres.ListenForNotifications(ctx, db, tasks.ReadyChannel, func(string) { notify() })
		if err == nil || ctx.Err() != nil {
			return
		}
		slog.WarnContext(ctx, "agent_task_notifications_lost", "error", err)
		select {
		case <-ctx.Done():
		case <-time.After(reconnectDelay):
		}
	}
}

// Package logging configures process-wide structured operational logs.
package logging

import (
	"io"
	"log/slog"
	"os"
	"strings"
)

// New returns a JSON logger suitable for container stdout collection. The
// service attribute lets logs from different services share one sink; messages words
// the application's events.
func New(service string, messages Messages) *slog.Logger {
	return newLogger(os.Stdout, service, os.Getenv("LOG_LEVEL"), messages)
}

// newLogger falls back to INFO for an unrecognised level and says so, rather than
// silently ignoring a typo such as "verbose".
func newLogger(output io.Writer, service, rawLevel string, messages Messages) *slog.Logger {
	level := slog.LevelInfo
	raw := strings.TrimSpace(rawLevel)
	invalid := raw != "" && level.UnmarshalText([]byte(raw)) != nil
	if invalid {
		level = slog.LevelInfo
	}
	handler := slog.NewJSONHandler(output, &slog.HandlerOptions{Level: level})
	logger := slog.New(NewHandler(handler, messages)).With("service", service)
	if invalid {
		logger.Warn("log_level_invalid", "value", raw, "fallback_level", level.String())
	}
	return logger
}

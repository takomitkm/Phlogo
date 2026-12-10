// Package observability provides structured JSON logging plus secret detection.
// Go port of `crates/observability`.
package observability

import (
	"log/slog"
	"os"
	"strings"

	"github.com/takomitkm/PhlogoGnosis/observability/redact"
)

// Init initializes the global JSON logger with secret-field detection.
func Init(service string) {
	level := slog.LevelInfo
	switch strings.ToLower(os.Getenv("RUST_LOG")) {
	case "debug":
		level = slog.LevelDebug
	case "warn", "warning":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	handler := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})
	slog.SetDefault(slog.New(redact.NewHandler(handler)))
	slog.Info("observability initialized", "service", service)
}

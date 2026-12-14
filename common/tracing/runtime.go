package tracing

import (
	"context"
	"log/slog"
	"os"
	"strconv"

	"seckill-common/config"
)

type Kind uint8

const (
	Internal Kind = iota
	Server
	Client
	Producer
	Consumer
)

type Span interface {
	Finish(error)
	String(string, string)
	Int(string, int64)
}

type backend interface {
	bind(context.Context, string) context.Context
	extract(context.Context, string) context.Context
	id(context.Context) string
	parent(context.Context) string
	start(context.Context, string, Kind) (context.Context, Span)
}

// Both are set only at startup, before workers and listeners are started.
var install func(config.Config) (backend, func(context.Context) error, error)
var active backend

func noopShutdown(context.Context) error { return nil }

func InitTracing(cfg config.Config, logger *slog.Logger) func(context.Context) error {
	if v := os.Getenv("SECKILL_TRACE_ENABLED"); v != "" {
		cfg.TraceEnabled, _ = strconv.ParseBool(v)
	}
	disabled, _ := strconv.ParseBool(os.Getenv("OTEL_SDK_DISABLED"))
	if disabled {
		return noopShutdown
	}
	if os.Getenv("OTEL_TRACES_EXPORTER") == "none" {
		cfg.TraceEnabled = false
	}
	if install == nil && !cfg.TraceEnabled {
		return noopShutdown
	}
	if install == nil {
		if logger != nil {
			logger.Warn("tracing requested but no driver was built")
		}
		return noopShutdown
	}
	if endpoint := os.Getenv("SECKILL_TRACE_ENDPOINT"); endpoint != "" {
		cfg.TraceEndpoint = endpoint
	}
	driver, shutdown, err := install(cfg)
	if err != nil {
		if logger != nil {
			logger.Warn("trace init failed", "error", err)
		}
		return noopShutdown
	}
	active = driver
	if logger != nil {
		logger.Info("trace initialized", "export", cfg.TraceEnabled, "service", cfg.ServiceName)
	}
	return shutdown
}

func StartSpan(ctx context.Context, name, id string, kind Kind) (context.Context, Span, string) {
	ctx, id = EnsureTraceID(ctx, id)
	if active == nil {
		return ctx, nil, id
	}
	ctx, span := active.start(ctx, name, kind)
	return ctx, span, id
}

func EndSpan(span Span, err error) {
	if span != nil {
		span.Finish(err)
	}
}

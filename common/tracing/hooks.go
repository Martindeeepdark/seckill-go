package tracing

import (
	"context"
	"time"
)

// Inject writes wire metadata at the transport boundary, independently of payload IDs.
func Inject(ctx context.Context, fallback string, set func(string, string)) {
	id := TraceID(ctx)
	if id == "" {
		id = fallback
	}
	if id != "" {
		set(HeaderTraceID, id)
		set(HeaderRequestID, id)
	}
	if parent := TraceParent(ctx); parent != "" {
		set(HeaderTraceParent, parent)
	}
}

// PrepareWorker keeps only correlation metadata, never the HTTP request or its deadline.
func PrepareWorker(ctx context.Context) func(context.Context, func(context.Context) error) error {
	parent, id := TraceParent(ctx), TraceID(ctx)
	return func(worker context.Context, next func(context.Context) error) (err error) {
		worker, _ = ContextFromParent(worker, parent, "", id)
		worker, span, _ := StartSpan(worker, "seckill.gateway.worker", "", Internal)
		defer func() { EndSpan(span, err) }()
		return next(worker)
	}
}

func Consume[T any](ctx context.Context, name string, due time.Time, body T, next func(context.Context, T) error) (err error) {
	ctx, span, _ := StartSpan(ctx, name, "", Consumer)
	if span == nil {
		return next(ctx, body)
	}
	if !due.IsZero() {
		span.Int("job.lateness_ms", max(0, time.Since(due).Milliseconds()))
	}
	defer func() {
		outcome := "succeeded"
		if err != nil {
			outcome = "failed"
		}
		span.String("job.outcome", outcome)
		EndSpan(span, err)
	}()
	return next(ctx, body)
}

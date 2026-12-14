package tracing

import (
	"context"
	"errors"
	"testing"
	"time"

	commonlogs "github.com/Martindeeepdark/go-common/logs"
	"seckill-common/config"
)

func TestWorkerIsolationAndTransport(t *testing.T) {
	previous := active
	active = nil
	t.Cleanup(func() { active = previous })
	t.Setenv("OTEL_SDK_DISABLED", "true")
	t.Setenv("SECKILL_TRACE_ENABLED", "true")
	stop := InitTracing(config.Config{}, nil)
	defer stop(context.Background())
	if active != nil {
		t.Fatal("unexpected SDK")
	}
	id := NewTraceID()
	parent := "00-" + id + "-1234567890abcdef-01"
	request, cancel := context.WithCancel(context.Background())
	ctx, _ := ContextFromParent(request, parent, "", "")
	run := PrepareWorker(ctx)
	cancel()
	sentinel := errors.New("test failure")
	err := run(context.Background(), func(worker context.Context) error {
		if worker.Err() != nil {
			t.Fatal("worker inherited HTTP cancellation")
		}
		headers := map[string]string{}
		Inject(worker, "", func(k, v string) { headers[k] = v })
		consumer, _ := ContextFromCarrier(context.Background(), func(k string) string { return headers[k] }, "")
		return Consume(consumer, "job", time.Time{}, "order", func(c context.Context, body string) error {
			if body != "order" || commonlogs.TraceID(c) != id || TraceParent(c) != parent {
				t.Fatal("lost correlation")
			}
			return sentinel
		})
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("handler error changed: %v", err)
	}
}
